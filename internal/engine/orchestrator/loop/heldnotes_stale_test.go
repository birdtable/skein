package loop

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/tickets"
	"github.com/birdtable/skein/internal/plan"
)

// A held note is dropped for its ticket only by what changed since it was
// sent: a ticket that closed or moved since. A note pointing at a pull
// request that had already landed when it was sent is kept, as is one whose
// ticket was not read then, and a note younger than tickets.KeptFor is not
// judged by its ticket at all, since its state may be read from before the
// note.
//
// What it costs when this fails: a send's own sweep drops the note it has
// just posted, and says "nothing is held"; or the worker's round drops a
// fresh note against a state read before it. Either way, a seat never gets
// a note its sender was told was delivered.
func TestAHeldNoteIsDroppedOnlyForWhatItsTicketDidSinceItWasSent(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	old := now.Add(-2 * tickets.KeptFor)
	c := &Crew{Say: func(string, ...any) {}}
	states := map[string]string{"me/acme#1": "closed|v1", "me/acme#2": "open|later"}
	for _, tc := range []struct {
		name string
		n    Note
		drop bool
	}{
		{"closed since it was sent", Note{Ticket: "me/acme#1", Seen: "open|v1", At: old}, true},
		{"moved since it was sent", Note{Ticket: "me/acme#2", Seen: "open|v1", At: old}, true},
		{"closed already when it was sent", Note{Ticket: "me/acme#1", Seen: "closed|v1", At: old}, false},
		{"its ticket unread when it was sent", Note{Ticket: "me/acme#1", At: old}, false},
		{"younger than a state may be kept", Note{Ticket: "me/acme#1", Seen: "open|v1", At: now.Add(-time.Minute)}, false},
		{"just sent, naming a landed pull request", Note{Ticket: "me/acme#1", Seen: "closed|v1", At: now}, false},
	} {
		why := c.stale(tc.n, now, 12*time.Hour, true, states, nil)
		if (why != "") != tc.drop {
			t.Errorf("%s: stale says %q, want dropped %v", tc.name, why, tc.drop)
		}
	}
}

// droppedBy is a Mail that records who each dropped note's ledger line names.
type droppedBy struct {
	Mail
	by []string
}

func (m *droppedBy) Drop(context.Context, string, string, string, string, time.Time) error {
	return nil
}

func (m *droppedBy) Dropped(_ context.Context, _, _ string, _ Note, out Out) {
	m.by = append(m.by, out.By)
}

// A held note dropped for its rule is dropped by skein, whoever ran the
// command whose sweep found it: the crew of a person's command says the
// operator, and the drop's ledger line still names skein.
//
// What it costs when this fails: the ledger says the operator took a note out
// of an agent's inbox unread, at an hour when no person ran anything.
func TestAHeldNoteDroppedForItsRuleNamesSkein(t *testing.T) {
	t.Parallel()
	m := &droppedBy{}
	c := &Crew{Roster: &formation.Formation{Project: "acme"}, Mail: m, By: formation.Operator,
		Say: func(string, ...any) {}, Dry: func() bool { return false }, Now: time.Now}
	if !c.dropHeld(t.Context(), "builder-2", Note{ID: "send-1", From: "builder-2"}, "held 13h, past held_note_ttl (12h)") {
		t.Fatal("the note was not dropped")
	}
	if len(m.by) != 1 || m.by[0] != plan.BySkein {
		t.Errorf("the drop's ledger line names %q, want %q", m.by, plan.BySkein)
	}
}
