package observe_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent whose start is held is queued, with the hold's reason, in status
// and in the app alike, whether the ledger or skein-engine holds it, and only
// where it runs nothing: a pane that runs, one nobody could read and a live
// session speak first. One just started reads starting until its record lands,
// and a live session is what Claude reports of it, a turn yet or none (G-353).
//
// What it costs when this fails: the app says queued of an agent that waits
// at a dialog, or stopped of one the queue is about to start, while skein
// agent says otherwise, and a person starts or leaves the wrong one.
func TestQueuedOrStarting(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the environment (t.Setenv)
	const reason = "machine cap 4 reached"
	const young = 10 * time.Second
	queued := answer{contract.Queued, "queued: " + reason}
	gone := &observe.Pane{Hold: spec.Holding{Is: spec.HoldGone, Exit: new(1)}}
	runs := &observe.Pane{Hold: spec.Holding{Is: spec.HoldHeld}}
	unread := &observe.Pane{Err: errors.New("no answer")}
	const paneUnread = "no session record, and whether its pane still runs the launcher could not say: no answer"
	started, again := []string{ledger.Started}, []string{ledger.Started, ledger.Queued}
	live := func(status string) map[string]string { return map[string]string{"4400.json": record(livePID, status)} }
	for _, s := range []situation{ //nolint:paralleltest // serial: as its test
		{name: "never started, the ledger holds it", ledger: []string{ledger.Queued}, want: queued},
		{name: "never started, the Engine holds it", held: reason, want: queued},
		{name: "both hold it, the Engine's reason", ledger: []string{ledger.Queued}, reason: "behind hub", held: reason, want: queued},
		{name: "ended clean, then held", ledger: []string{ledger.Started, ledger.Closed, ledger.Queued}, want: queued},
		{name: "its pane gone, the ledger holds it", ledger: again, pane: gone, want: queued},
		{name: "its pane gone, the Engine holds it", ledger: started, held: reason, pane: gone, want: queued},
		{name: "unknown, its process gone", files: map[string]string{"4999.json": record(deadPID, "busy")}, held: reason, want: queued},
		{name: "its pane runs, the ledger holds it", ledger: again, pane: runs, want: answer{contract.WaitingOnYou, ""}, note: contract.AtDialog},
		{name: "its pane runs, the Engine holds it", ledger: started, held: reason, pane: runs, want: answer{contract.WaitingOnYou, ""}, note: contract.AtDialog},
		{name: "its pane unread, held", ledger: again, held: reason, pane: unread, want: answer{contract.Unknown, paneUnread}},
		{name: "a live session, held", files: live("busy"), ledger: again, held: reason, want: answer{contract.Working, ""}},
		{name: "just started", ago: young, ledger: started, want: answer{contract.Starting, ""}},
		{name: "just started, its pane runs, held", ago: young, ledger: again, held: reason, pane: runs, want: answer{contract.Starting, ""}},
		{name: "live and idle, no turn yet", files: live("idle"), ledger: started,
			transcript: `{"type":"system","subtype":"informational","sessionId":"` + session + `","timestamp":"2026-10-21T11:30:05.000Z","content":"ready"}` + "\n",
			want:       answer{contract.Idle, ""}},
	} {
		t.Run(s.name, func(t *testing.T) {
			if s.reason == "" {
				s.reason = reason
			}
			status, view, notes := s.said(t)
			if got := (answer{status.State, status.Why}); got != s.want || status.Note != s.note {
				t.Errorf("status says %+v, noting %q, want %+v, noting %q", got, status.Note, s.want, s.note)
			}
			if got := strings.Join(notes, "; "); view != s.want || got != s.note {
				t.Errorf("the app says %+v, noting %q, want %+v, noting %q", view, got, s.want, s.note)
			}
		})
	}
}
