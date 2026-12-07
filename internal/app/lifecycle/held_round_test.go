package lifecycle

import (
	"strings"
	"testing"
)

// The queued ending names the holder and what delivers the
// note: the watch, or, with none, the agent's hook or the line to run.
func TestAQueuedNoteSaysWhoHoldsTheRoundAndWhatDeliversIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		watching bool
		want     string
	}{
		{true, "The watch delivers it in its next round"},
		{false, "No watch runs, so it waits until builder's hook takes it"},
	} {
		got := QueuedUnderRound("acme", "builder", "skein up --apply --watch, pid 38093", "skein send", c.watching)
		if !strings.HasPrefix(got, "queued, not delivered: what is held for builder waits in its inbox, as acme's round lock is held (by skein up --apply --watch, pid 38093)") ||
			!strings.Contains(got, c.want) {
			t.Errorf("watching %v: %s", c.watching, got)
		}
	}
}
