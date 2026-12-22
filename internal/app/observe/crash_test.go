package observe_test

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/facts/ledger"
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

// logged is the ledger's own reading of its lines.
type logged []ledger.Line

func (l logged) Runs(agent string) plan.Runs { return plan.Runs(ledger.RunsOf(l, agent)) }

// A run that a line about something else follows, a note's or a budget
// warning's, still has its start and its end read against the boot: a
// session the runtime saw end before the boot ended, one it did not went
// down with the machine, and events that can't be read say neither.
//
// What it costs when this fails: an agent sent a note is not restarted after
// a reboot, or one that had ended before the reboot is restarted as a crash.
func TestCrashReadsTheEndOfARunANoteFollowed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	started, boot := now.Add(-3*time.Hour), now.Add(-time.Hour)
	ended := spec.SpoolEvent{Agent: "hub", Kind: spec.SpoolSessionEnd, TS: started.Add(time.Hour)}
	for _, after := range []string{spec.LedgerSent, spec.LedgerBudgetWarned} {
		log := logged{{At: started, Agent: "hub", Action: ledger.Started}, {At: started.Add(time.Minute), Agent: "hub", Action: after}}
		for name, c := range map[string]struct {
			spool spec.SpoolRead
			want  spec.Tri
		}{
			"no end seen": {want: spec.No},
			"end seen":    {spool: spec.SpoolRead{Events: []spec.SpoolEvent{ended}}, want: spec.Yes},
			"unread":      {spool: spec.SpoolRead{Unread: []string{"the Engine did not answer"}}, want: spec.Unread},
		} {
			var from time.Time
			w := plan.World{Observed: map[string]plan.Observed{"hub": {Dead: true}}}
			observe.Crash(&w, observe.Crashes{
				Boot:  func() (*time.Time, []string) { return &boot, nil },
				Log:   func() (observe.RunLog, error) { return log, nil },
				Spool: func(at time.Time) (spec.SpoolRead, error) { from = at; return c.spool, nil },
			})
			if o := w.Observed["hub"]; !o.RanAt.Equal(started) || !from.Equal(started) || o.EndSeen != c.want {
				t.Errorf("%s, after a %q line: ran at %v, events read from %v, end seen %v, want %v, %v and %v", name, after, o.RanAt, from, o.EndSeen, started, started, c.want)
			}
		}
	}
}
