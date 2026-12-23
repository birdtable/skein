package cmd

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A queued wake's cause is the send's too, so the run's last line says
// queued and not the bare refusal of its exit code.
func TestASendsEndingKeepsTheWakesCause(t *testing.T) {
	t.Parallel()
	for _, e := range []ui.Ending{
		ui.Refused("builder is queued 1st").Because(reasons.CauseQueued),
		ui.Done("builder is woken").Because(reasons.CauseQueued),
	} {
		if got := postedEnd("builder", e).Reason(); got != reasons.CauseQueued {
			t.Errorf("%s: the send's ending names %q, want %q", e.Word(), got, reasons.CauseQueued)
		}
	}
}
