package watch

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An agent whose pane runs and whose Claude has no session is told of, and
// stays one episode while that holds: an attention event of its session,
// which skein did not read the wait from, gives no new note.
func TestAWaitReadFromThePaneIsOneEpisode(t *testing.T) {
	t.Parallel()
	a := builder
	a.State, a.Note, a.Started = contract.WaitingOnYou, contract.AtDialog, t0
	key := func(minute int, events ...spec.SpoolEvent) string {
		t.Helper()
		f := Assess(a, events, t0.Add(time.Duration(minute)*time.Minute), Defaults)
		if len(f) != 1 || f[0].Kind != WaitingInput || f[0].Lead != "shop-lead" || !f[0].Since.Equal(t0) {
			t.Fatalf("at %d: %+v", minute, f)
		}
		return f[0].Key()
	}
	idle := map[string]any{"why": "idle"}
	first := key(1)
	for _, got := range []string{key(3, ev(2, spec.SpoolAttention, idle)), key(9, ev(2, spec.SpoolAttention, idle), ev(8, spec.SpoolAttention, idle))} {
		if got != first {
			t.Errorf("a new episode %q after %q, with nothing changed", got, first)
		}
	}
	th := Thresholds{WaitAfter: 10 * time.Minute}
	if due := waitDue(a, []spec.SpoolEvent{ev(8, spec.SpoolAttention, idle)}, th); !due.Equal(t0.Add(10 * time.Minute)) {
		t.Errorf("due %v", due)
	}
}
