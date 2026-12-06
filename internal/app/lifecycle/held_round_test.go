package lifecycle

import (
	"strings"
	"testing"
)

// The queued ending names the holder and what delivers the
// note: the watch by its pid, a watch an older skein runs with no pid, or,
// with none, the agent's hook or the line to run.
func TestAQueuedNoteSaysWhoHoldsTheRoundAndWhatDeliversIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		watching bool
		pid      int
		want     string
	}{
		{true, 38093, "The watch (pid 38093) delivers it in its next round"},
		{true, 0, "The watch delivers it in its next round"},
		{false, 0, "No watch runs, so it waits until builder's hook takes it"},
	} {
		got := QueuedUnderRound("acme", "builder", "skein up --apply --watch, pid 38093", "skein send", c.watching, c.pid)
		if !strings.HasPrefix(got, "queued, not delivered: what is held for builder waits in its inbox, as acme's round lock is held (by skein up --apply --watch, pid 38093)") ||
			!strings.Contains(got, c.want) {
			t.Errorf("watching %v pid %d: %s", c.watching, c.pid, got)
		}
	}
}
