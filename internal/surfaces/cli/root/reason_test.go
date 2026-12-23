package root

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The line names the ending's own cause first, then what a step on the way
// read (the Engine down), then the kind's: a start that queued says so
// though it ends 0, and a code another program gave is passed on bare.
//
// What it costs when this fails: a refused stop over unsaved work reads as
// the Engine's fault, a queue says nothing a script can wait on, or a job's
// failing test run ends on a line skein made up for it.
func TestTheReasonLineNamesTheCauseFirst(t *testing.T) {
	t.Parallel()
	queued := ui.StoppedAt("started 0, 1 queued", "skein fleet start --apply --watch").Because(reasons.CauseQueued)
	unsaved := ui.Refused("hub is left running").Because(reasons.CauseUnsavedWork)
	plain := ui.Refused("not this run's to do")
	for _, c := range []struct {
		name   string
		code   int
		ended  *ui.Ending
		cause  reasons.Token
		passed bool
		want   string
	}{
		{"a queue, ending 0", 0, &queued, "", false, "reason: queued · retry: no"},
		{"a queue its command named, ending 0", 0, nil, reasons.CauseQueued, false, "reason: queued · retry: no"},
		{"a done run", 0, nil, reasons.CauseEngineDown, false, ""},
		{"the ending's cause over the step's", 5, &unsaved, reasons.CauseEngineDown, false, "reason: unsaved_work · retry: no"},
		{"the step's cause", 4, &plain, reasons.CauseEngineDown, false, "reason: engine_down · retry: no"},
		{"the kind's", 5, &plain, "", false, "reason: refused · retry: no"},
		{"busy", 3, nil, "", false, "reason: busy · retry: safe"},
		{"another program's code", 1, nil, "", true, ""},
	} {
		if got := reasonLine(c.code, c.ended, c.cause, c.passed); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
