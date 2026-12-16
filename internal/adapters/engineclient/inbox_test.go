package engineclient

import (
	"context"
	"fmt"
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
