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
