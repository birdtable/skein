package root

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A start with no name, or an empty one, is a usage error that names the
// whole fleet's own command, with the reason no_name, and starts nothing.
//
// What it costs when this fails: a script that drops an agent's name starts
// the fleet, or reads only that an argument is missing.
func TestAStartWithNoNameStartsNothing(t *testing.T) { //nolint:paralleltest // serial: it reads the run's cause
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"agent", "start"}, "skein agent start: name an agent. The whole fleet is: skein fleet start"},
		{[]string{"agent", "start", ""}, "skein agent start: the agent's name is empty. Name one."},
	} {
		ui.Fresh()
		r := newRoot("", "")
		r.SetArgs(c.args)
		err := r.Execute()
		if err == nil || err.Error() != c.want || exitFor(err) != 2 {
			t.Errorf("%q ended %v, exit %d; want %q, exit 2", c.args, err, exitFor(err), c.want)
		}
		if got := reasonLine(exitFor(err), nil, ui.Cause.Load(), false); got != "reason: no_name · retry: no" || ui.Cause.Load() != reasons.CauseNoName {
			t.Errorf("%q: its last line is %q", c.args, got)
		}
	}
	ui.Fresh()
}
