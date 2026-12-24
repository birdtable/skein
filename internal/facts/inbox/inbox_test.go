package inbox

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Notes are delivered once each, in order, from many posters, the watched
// file 0600; a long or multi-line note is one line, cut.
func TestNotesAreTakenOnce(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	if n, err := Take(t, d, "acme", "hub"); err != nil || n != nil {
		t.Errorf("an empty inbox: %v %v", n, err)
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			_ = Post(t.Context(), d, "acme", "hub", Note{ID: string(rune('a' + i)), At: time.Now(), From: "builder-2", Text: "note"})
		})
	}
	wg.Wait()
	if n, err := Take(t, d, "acme", "hub"); err != nil || len(n) != 20 {
		t.Fatalf("%d %v", len(n), err)
	}
	if n, _ := Take(t, d, "acme", "hub"); len(n) != 0 {
		t.Error("taken twice")
	}
	_ = Post(t.Context(), d, "acme", "hub", Note{From: "skein", Text: strings.Repeat("a\n", 900)})
	n, _ := Take(t, d, "acme", "hub")
	if len(n) != 1 || strings.Contains(n[0].Text, "\n") || len(n[0].Text) > MaxText+4 {
		t.Errorf("%+v", n)
	}
	if w := Wake(n[:0]); w != "" {
		t.Error(w)
	}
	p, _ := Path(d, "acme", "hub")
	if st, _ := os.Stat(p); testkit.KeepsModes(t) && st.Mode().Perm() != 0o600 {
		t.Error(st.Mode())
	}
	if err := Post(t.Context(), d, "Bad", "x", Note{}); err == nil {
		t.Error("a name that is no name")
	}
	if _, err := Take(t, d, "acme", "Bad"); err == nil {
		t.Error("a name that is no name")
	}
}

// Pending counts the notes not yet taken, and takes none: 0 for no inbox,
// then each post, then 0 once the hook took them.
func TestPendingCountsWithoutTaking(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	if n, err := Pending(d, "acme", "hub"); err != nil || n != 0 {
		t.Errorf("no inbox: %d %v", n, err)
	}
	for range 3 {
		if err := Post(t.Context(), d, "acme", "hub", Note{From: "skein", Text: "note"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if n, err := Pending(d, "acme", "hub"); err != nil || n != 3 {
			t.Errorf("three posted: %d %v", n, err)
		}
	}
	if got, _ := Take(t, d, "acme", "hub"); len(got) != 3 {
		t.Errorf("Pending took notes: %d left to take", len(got))
	}
	if n, err := Pending(d, "acme", "hub"); err != nil || n != 0 {
		t.Errorf("all taken: %d %v", n, err)
	}
	if _, err := Pending(d, "acme", "Bad"); err == nil {
		t.Error("a name that is no name")
	}
}

// Held reads the notes a woken agent starts with and takes none; TakeTo
// takes those and leaves a note posted after the read for the hook.
func TestHeldNotesAreTakenOnlyUpToTheRead(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	if n, mark, err := Held(d, "acme", "builder-2"); err != nil || n != nil || mark != 0 {
		t.Errorf("no inbox: %v %d %v", n, mark, err)
	}
	for _, s := range []string{"first", "second"} {
		if err := Post(t.Context(), d, "acme", "builder-2", Note{From: "hub", Text: s}); err != nil {
			t.Fatal(err)
		}
	}
	held, mark, err := Held(d, "acme", "builder-2")
	if err != nil || len(held) != 2 || held[0].Text != "first" {
		t.Fatalf("%+v %v", held, err)
	}
	if again, _, _ := Held(d, "acme", "builder-2"); len(again) != 2 {
		t.Error("Held took them")
	}
	_ = Post(t.Context(), d, "acme", "builder-2", Note{From: "hub", Text: "third"})
	if err := TakeTo(t.Context(), d, "acme", "builder-2", mark); err != nil {
		t.Fatal(err)
	}
	n, _ := Take(t, d, "acme", "builder-2")
	if len(n) != 1 || n[0].Text != "third" {
		t.Errorf("after TakeTo: %+v", n)
	}
	if err := TakeTo(t.Context(), d, "acme", "builder-2", 1); err != nil {
		t.Fatal(err)
	}
	if left, _ := Pending(d, "acme", "builder-2"); left != 0 {
		t.Errorf("a lower mark gave back %d notes", left)
	}
}

// A nudge changes the watched file and is no note: nothing more is pending, and
// what was held is still taken once.
func TestANudgeIsNoNote(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	_ = Post(t.Context(), d, "acme", "hub", Note{From: "builder-2", Text: "PR 90 is ready"})
	if err := Nudge(t.Context(), d, "acme", "hub"); err != nil {
		t.Fatal(err)
	}
	if n, _ := Pending(d, "acme", "hub"); n != 1 {
		t.Errorf("pending after a nudge: %d", n)
	}
	if n, _ := Take(t, d, "acme", "hub"); len(n) != 1 || n[0].Text != "PR 90 is ready" {
		t.Errorf("%+v", n)
	}
}

// A note with no text holds nothing and writes the watched file: it is a
// nudge, as a stand-down request posts it, and nothing is delivered for it.
//
// What it costs when this fails: a stand-down wakes the agent with an empty
// note, and status counts a note that says nothing as one never taken.
func TestANoteWithNoTextIsANudge(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	p, _ := Path(d, "acme", "builder-2")
	before := Stamp(p)
	if err := Post(t.Context(), d, "acme", "builder-2", Note{ID: "standdown-1", At: time.Now(), From: "skein"}); err != nil {
		t.Fatal(err)
	}
	if Stamp(p) == before {
		t.Error("a note with no text did not write the watched file")
	}
	if notes, _, err := Held(d, "acme", "builder-2"); err != nil || len(notes) != 0 {
		t.Errorf("a note with no text is held: %+v, %v", notes, err)
	}
	if err := Post(t.Context(), d, "acme", "Bad", Note{From: "skein"}); err == nil {
		t.Error("a nudge to a name that is no name")
	}
}

// A quiet note is told to an agent that runs and comes with the notes that
// wake it, and wakes nothing: Pending does not count it, Held returns it.
//
// What it costs when this fails: telling a sleeping lead that its worker
// started on a dispatch starts the lead.
func TestAQuietNoteWakesNothing(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	if err := Post(t.Context(), d, "acme", "hub", Note{ID: "q", From: "skein", Text: "builder started", Quiet: true}); err != nil {
		t.Fatal(err)
	}
	if n, err := Pending(d, "acme", "hub"); err != nil || n != 0 {
		t.Errorf("pending %d %v", n, err)
	}
	if notes, _, err := Held(d, "acme", "hub"); err != nil || len(notes) != 1 {
		t.Errorf("held %v %v", notes, err)
	}
	if err := Post(t.Context(), d, "acme", "hub", Note{ID: "n", From: "builder", Text: "B-1 done"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := Pending(d, "acme", "hub"); n != 1 {
		t.Errorf("a real note beside it: pending %d", n)
	}
}

// A long note's file is named by its text, so a dry run names the file its
// apply writes: the same text the same name, another text another.
func TestABodyIsNamedByItsText(t *testing.T) {
	a, b := BodyID("the brief"), BodyID("the brief")
	if a != b || !strings.HasPrefix(a, "send-") || len(a) != len("send-")+12 {
		t.Errorf("BodyID gives %q, then %q", a, b)
	}
	if c := BodyID("the brief, again"); c == a {
		t.Errorf("two texts share the name %q", c)
	}
}

// Take reads the notes held and takes them at once, which the hook does
// not: it takes them after its wake is written.
func Take(t *testing.T, d paths.Dirs, project, agent string) ([]Note, error) {
	t.Helper()
	notes, mark, err := Held(d, project, agent)
	if err != nil {
		return nil, err
	}
	return notes, TakeTo(t.Context(), d, project, agent, mark)
}

// A withdrawn note is gone from what is held and what wakes, while the
// notes round it stay. A
// newer note on the same ticket from the same sender replaces the held one;
// another sender's, another ticket's and a ticketless one are left.
//
// What it costs when this fails: a note a lead took back still wakes the
// agent, or a replacement takes another lead's note with it.
func TestADroppedNoteIsNotHeldAndANewerOneOnTheSameTicketReplacesIt(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	post := func(id, from, ticket string) Note {
		n := Note{ID: id, At: at, From: from, Text: "note " + id, Ticket: ticket}
		if err := Post(t.Context(), d, "acme", "builder", n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	post("send-1", "hub", "acme/shop#62")
	post("send-2", "hub", "acme/shop#63")
	post("msg-3", "lead", "acme/shop#62")
	post("send-4", "hub", "")
	if n, err := Pending(d, "acme", "builder"); err != nil || n != 4 {
		t.Fatalf("pending: %d, %v", n, err)
	}
	if err := Drop(t.Context(), d, "acme", "builder", spec.LetGo{IDs: []string{"send-2"}, At: at, Why: "withdrawn by hub"}); err != nil {
		t.Fatal(err)
	}
	notes, _, err := Held(d, "acme", "builder")
	if err != nil || len(notes) != 3 {
		t.Fatalf("after a drop: %d notes, %v", len(notes), err)
	}

	newer := Note{ID: "send-5", At: at, From: "hub", Text: "62 is deferred", Ticket: "acme/shop#62"}
	gone, err := Replace(t.Context(), d, "acme", "builder", newer, at)
	if err != nil || len(gone) != 1 || gone[0].ID != "send-1" {
		t.Fatalf("replaced: %+v, %v", gone, err)
	}
	if gone, _ := Replace(t.Context(), d, "acme", "builder", Note{ID: "send-6", From: "hub", Text: "no ticket"}, at); len(gone) != 0 {
		t.Errorf("a note with no ticket replaced %+v", gone)
	}
	if err := Post(t.Context(), d, "acme", "builder", newer); err != nil {
		t.Fatal(err)
	}
	notes, _, _ = Held(d, "acme", "builder")
	var ids []string
	for _, n := range notes {
		ids = append(ids, n.ID)
	}
	if got := strings.Join(ids, " "); got != "msg-3 send-4 send-5" {
		t.Errorf("held after the replacement: %s", got)
	}
	mine, _ := HeldFrom(d, "acme", "builder", "hub")
	if len(mine) != 2 || mine[0].ID != "send-4" || mine[1].ID != "send-5" {
		t.Errorf("hub's held notes: %+v", mine)
	}

	// the cursor takes the notes it was read to, a drop among them
	_, mark, _ := Held(d, "acme", "builder")
	if err := TakeTo(t.Context(), d, "acme", "builder", mark); err != nil {
		t.Fatal(err)
	}
	if n, _ := Pending(d, "acme", "builder"); n != 0 {
		t.Errorf("%d pending after the take", n)
	}
}

// A kick holds no note: it writes the watched file, so a hook fires and
// delivers what a window held, and what is held stays as it was.
//
// What it costs when this fails: a held note waits on a hook that may not
// come, or a kick is delivered as a note.
func TestAKickCarriesNoNote(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 10, 28, 11, 0, 0, 0, time.UTC)
	if err := Post(t.Context(), d, "acme", "designer", Note{ID: "n1", At: at, From: "hub", Text: "62 is yours", Hold: "30m"}); err != nil {
		t.Fatal(err)
	}
	p, _ := Path(d, "acme", "designer")
	before := Stamp(p)
	if err := Kick(t.Context(), d, "acme", "designer", at); err != nil {
		t.Fatal(err)
	}
	if Stamp(p) == before {
		t.Error("a kick did not write the watched file")
	}
	notes, _, err := Held(d, "acme", "designer")
	if err != nil || len(notes) != 1 || notes[0].ID != "n1" {
		t.Errorf("held after a kick: %+v %v", notes, err)
	}
}

// The inbox's port carries a note's ticket both ways: posted through it,
// and listed back.
//
// What it costs when this fails: a note posted through the port is not
// dropped when its ticket closes, since the inbox never knew the ticket.
func TestThePortCarriesTheNotesTicket(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	n := spec.InboxNote{ID: "n1", At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC), From: "hub", Text: "look", Ticket: "me/acme#12"}
	if err := (Port{}).Post(t.Context(), state, "acme", "builder-2", n); err != nil {
		t.Fatal(err)
	}
	got, err := Port{}.Waiting(state, "acme", "builder-2")
	if err != nil || len(got) != 1 || got[0].Ticket != n.Ticket || got[0].Text != n.Text {
		t.Errorf("the port lists %+v (%v), want the note about %s", got, err, n.Ticket)
	}
}
