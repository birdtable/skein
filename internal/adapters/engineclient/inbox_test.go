package engineclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fullInbox is a fleet whose one agent holds notes, each read whole.
type fullInbox struct {
	rowsKeeper
	notes []spec.HeldNote
}

func (k *fullInbox) Ledger(context.Context, string, bool) (door.Rows, error) { return k, nil }

func (k *fullInbox) HoldNote(context.Context, spec.HeldNote) error { return nil }

func (k *fullInbox) HeldNotes(context.Context, string, string, string) ([]spec.HeldNote, error) {
	return k.notes, nil
}

func (k *fullInbox) HandNotes(context.Context, string, string, string, []string, time.Time) error {
	return nil
}

func (k *fullInbox) DropNotes(context.Context, string, string, string, spec.LetGo) error { return nil }

// An agent's inbox longer than one answer may hold comes back whole, by
// mark, a page at a time, read at once or held for the agent's wait.
//
// What it costs when this fails: an agent that was down while a thousand
// notes came for it can never be handed one, since every read of its inbox
// ends with "unexpected EOF".
func TestTheClientReadsAnInboxPastOneAnswer(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	k := &fullInbox{}
	for i := range 1200 {
		k.notes = append(k.notes, spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-2", ID: fmt.Sprintf("send-%04d", i),
			At: at, From: "hub", Text: strings.Repeat("x", spec.InboxMaxText), Seq: int64(i), Quiet: true})
	}
	c := servedQueue(t, k)
	for name, read := range map[string]func() ([]spec.HeldNote, error){
		"HeldNotes": func() ([]spec.HeldNote, error) { return c.HeldNotes(t.Context(), "acme", "box", "builder-2") },
		"HeldNotesWithin": func() ([]spec.HeldNote, error) {
			return c.HeldNotesWithin(t.Context(), "acme", "box", "builder-2", time.Second)
		},
	} {
		got, err := read()
		if err != nil {
			t.Errorf("%s of %d notes: %v", name, len(k.notes), err)
			continue
		}
		if len(got) != len(k.notes) {
			t.Errorf("%s: %d notes, want %d", name, len(got), len(k.notes))
			continue
		}
		for i, n := range got {
			if n.Seq != int64(i) || n.ID != k.notes[i].ID {
				t.Errorf("%s: note %d is %s at mark %d, want %s", name, i, n.ID, n.Seq, k.notes[i].ID)
				break
			}
		}
	}
}

func (k *fullInbox) FleetHeldNotes(context.Context, string, string) ([]spec.HeldNote, error) {
	return k.notes, nil
}

// A fleet's inboxes longer than one answer come back whole, by agent and
// then by mark, a page at a time, though two agents hold notes of the same
// mark and a page ends inside an agent's notes.
//
// What it costs when this fails: a read of the fleet's held notes loses or
// repeats the notes at each page's end, and an agent is woken twice for one
// note or never for another.
func TestTheClientReadsAFleetsInboxesPastOneAnswer(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	k := &fullInbox{}
	for _, agent := range []string{"builder-1", "builder-2", "hub"} {
		for i := range 400 {
			k.notes = append(k.notes, spec.HeldNote{Project: "acme", Machine: "box", Agent: agent, ID: fmt.Sprintf("%s-%04d", agent, i),
				At: at, From: "hub", Text: strings.Repeat("x", spec.InboxMaxText), Seq: int64(i), Quiet: true})
		}
	}
	got, err := servedQueue(t, k).FleetHeldNotes(t.Context(), "acme", "box")
	if err != nil {
		t.Fatalf("FleetHeldNotes of %d notes: %v", len(k.notes), err)
	}
	if len(got) != len(k.notes) {
		t.Fatalf("FleetHeldNotes: %d notes, want %d", len(got), len(k.notes))
	}
	for i, n := range got {
		if n.ID != k.notes[i].ID || n.Agent != k.notes[i].Agent {
			t.Fatalf("FleetHeldNotes: note %d is %s's %s, want %s's %s", i, n.Agent, n.ID, k.notes[i].Agent, k.notes[i].ID)
		}
	}
}

// notesDoor answers a held read with one note and a hand-out with done, and
// keeps what each asked.
type notesDoor struct {
	asked []string
	asks  []spec.EngineInboxAsk
}

func (d *notesDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var ask spec.EngineInboxAsk
	_ = json.NewDecoder(r.Body).Decode(&ask) //nolint:errcheck // an ask that is not its message fails the test's own reads of it
	d.asked, d.asks = append(d.asked, r.URL.RequestURI()), append(d.asks, ask)
	if r.URL.Path == spec.EngineInboxHandPath {
		_ = json.NewEncoder(w).Encode(spec.EngineDone{Contract: spec.DoorVersion}) //nolint:errcheck // the client's error says it
		return
	}
	_ = json.NewEncoder(w).Encode(spec.EngineInbox{Contract: spec.DoorVersion, Notes: []spec.EngineNote{{Agent: "builder-2", ID: "send-8", Seq: 8}}, More: true}) //nolint:errcheck // the client's error says it
}

// loopback is a LocalDialer to an HTTP test server.
type loopback struct{ addr string }

func (l loopback) Local(ctx context.Context, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", l.addr)
}

func (l loopback) Until(ctx context.Context, addr string, _ time.Time) (net.Conn, error) {
	return l.Local(ctx, addr)
}

// A read held for a note is one call, its wait and its mark in the ask, a
// longer wait than the door holds cut to what it does, and the page it
// answers handed on as it is; a nudge is a hand-out that names no note.
//
// What it costs when this fails: an idle session's wait pages through its
// inbox or gives up before the Engine would answer it.
func TestTheClientHoldsAReadForANoteInOneCall(t *testing.T) {
	t.Parallel()
	d := &notesDoor{}
	srv := httptest.NewServer(d)
	defer srv.Close()
	c := New("engine", loopback{srv.Listener.Addr().String()})
	got, err := c.NoteWithin(t.Context(), "acme", "box", "builder-2", 7, 48*time.Hour)
	if err != nil || len(got) != 1 || got[0].Seq != 8 {
		t.Fatalf("NoteWithin: %v, %v, want the note at mark 8", got, err)
	}
	if want := []string{spec.EngineInboxHeldPath + "?until=note&wait=24h0m0s"}; !slices.Equal(d.asked, want) {
		t.Errorf("it asked %q, want %q", d.asked, want)
	}
	if a := d.asks[0].After; a == nil || *a != 7 {
		t.Errorf("it asked after %v, want after 7", a)
	}
	if err := c.NudgeNotes(t.Context(), "acme", "box", "builder-2", time.Now()); err != nil {
		t.Fatal(err)
	}
	if last := d.asks[len(d.asks)-1]; d.asked[len(d.asked)-1] != spec.EngineInboxHandPath || len(last.IDs) != 0 || last.At.IsZero() {
		t.Errorf("the nudge asked %s with %+v, want a hand-out of no note", d.asked[len(d.asked)-1], last)
	}
}
