package loop

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/tickets"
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
