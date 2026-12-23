package observe

// The crash detector: what tells a host crash from an exit, for the plan's
// restart of an on-demand agent.

import (
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// RunLog is what Crash reads of the ledger.
type RunLog interface {
	Runs(agent string) plan.Runs
}

// Crashes are the reads Crash makes, each only once it needs it: the boot
// time only for a dead session, the spool only for a run from before the
// boot.
type Crashes struct {
	Boot  func() (*time.Time, []string)
	Log   func() (RunLog, error)
	Spool func(from time.Time) (spec.SpoolRead, error) // the session ends from then to now
}

// Crash gives the plan what it needs to tell a host crash from an exit: the
// machine's boot time, and for each exited session when skein last started it
// and whether the runtime saw it end since. An unread boot time or spool
// leaves the plan's rule as it was and says so (R5, R9).
func Crash(w *plan.World, r Crashes) {
	var dead []string
	for name, o := range w.Observed {
		if o.Dead {
			dead = append(dead, name)
		}
	}
	if len(dead) == 0 {
		return
	}
	boot, unread := r.Boot()
	if boot == nil {
		w.BootUnread = "the machine's boot time was not read"
		for _, u := range unread {
			if strings.HasPrefix(u, "boot time:") {
				w.BootUnread = u
			}
		}
		return
	}
	w.Boot = *boot
	log, err := r.Log()
	if err != nil {
		return
	}
	observeRuns(w, r, log, dead)
}

// observeRuns puts on each dead agent when it last ran and, for a run from
// before the boot, whether its end was seen.
func observeRuns(w *plan.World, r Crashes, log RunLog, dead []string) {
	var rd spec.SpoolRead
	var rdErr error
	var read bool
	for _, name := range dead {
		o := w.Observed[name]
		o.RanAt = log.Runs(name).Last
		if !o.RanAt.IsZero() && o.RanAt.Before(w.Boot) {
			if !read {
				read = true
				rd, rdErr = r.Spool(earliest(log, dead, o.RanAt))
			}
			o.EndSeen = endSeen(rd, rdErr, name, o.RanAt)
		}
		w.Observed[name] = o
	}
}

// earliest is the earliest start any of agents has, from or before it, so
// the spool is read once.
func earliest(log RunLog, agents []string, from time.Time) time.Time {
	for _, n := range agents {
		if t := log.Runs(n).Last; !t.IsZero() && t.Before(from) {
			from = t
		}
	}
	return from
}

// endSeen is whether the spool holds a session.end of agent after at.
func endSeen(rd spec.SpoolRead, err error, agent string, at time.Time) spec.Tri {
	if err != nil || len(rd.Unread) > 0 {
		return spec.Unread
	}
	for _, e := range rd.Of(agent) {
		if e.Kind == spec.SpoolSessionEnd && e.TS.After(at) {
			return spec.Yes
		}
	}
	return spec.No
}
