package observe_test

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// runs is a ledger whose every agent was last started at one time.
type runs struct{ last time.Time }

func (r runs) Runs(string) plan.Runs { return plan.Runs{Last: r.last} }

// A dead agent's last start and the end the runtime saw of it are read
// against the boot; with no boot time read neither is, and the reason is
// said.
//
// What it costs when this fails: a machine whose boot time is unknown has its
// exits read as crashes, or a reboot's dead panes are put to sleep.
func TestCrashReadsNothingOfARunWithoutTheBootTime(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	boot := now.Add(-time.Hour)
	for name, c := range map[string]struct {
		boot   *time.Time
		ran    bool
		unread string
	}{
		"rebooted": {boot: &boot, ran: true},
		"unread":   {unread: "boot time: no such file"},
	} {
		w := plan.World{Observed: map[string]plan.Observed{"hub": {Dead: true}}}
		observe.Crash(&w, observe.Crashes{
			Boot: func() (*time.Time, []string) { return c.boot, []string{c.unread} },
			Log: func() (observe.RunLog, error) {
				return runs{now.Add(-2 * time.Hour)}, nil
			},
			Spool: func(time.Time) (spec.SpoolRead, error) { return spec.SpoolRead{}, nil },
		})
		o := w.Observed["hub"]
		if o.RanAt.IsZero() == c.ran || w.BootUnread != c.unread || c.ran && o.EndSeen != spec.No {
			t.Errorf("%s: ran at %v, end seen %v, boot unread %q", name, o.RanAt, o.EndSeen, w.BootUnread)
		}
	}
}
