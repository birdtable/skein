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
// boot whose end Kept does not settle.
type Crashes struct {
	Boot  func() (*time.Time, []string)
	Log   func() (RunLog, error)
	Spool func(from time.Time) (spec.SpoolRead, error) // the session ends from then to now
	Kept  map[string]RunEnd                            // what an earlier Crash found, by agent
	Now   time.Time
}

// RunEnd is what a look for the end of an agent's run from before the boot
// found, kept so a run whose end is known, or known to be gone, is never
// looked for again: the hub of a fleet kept for months holds dozens.
type RunEnd struct {
	Ran  time.Time `json:"ran"`
	Seen bool      `json:"seen,omitempty"`
	None time.Time `json:"none,omitzero"` // the first look that found no end
	Last time.Time `json:"last,omitzero"` // and the last
}

// endsLate is how long an end may still come after a look found none: what
// a hook could not send, the Engine takes in as it starts.
const endsLate = 10 * time.Minute

// Equal is whether e and o say the same.
func (e RunEnd) Equal(o RunEnd) bool {
	return e.Ran.Equal(o.Ran) && e.Seen == o.Seen && e.None.Equal(o.None) && e.Last.Equal(o.Last)
}

// of is what e settles about the run started at ran, Unread for nothing.
func (e RunEnd) of(ran time.Time) spec.Tri {
	switch {
	case !e.Ran.Equal(ran):
		return spec.Unread
	case e.Seen:
		return spec.Yes
	case !e.None.IsZero() && e.Last.Sub(e.None) >= endsLate:
		return spec.No
	}
	return spec.Unread
}

// found is e after a look at now for the end of the run started at ran, which
// found seen; one that read nothing leaves what e had of that run.
func (e RunEnd) found(ran, now time.Time, seen spec.Tri) RunEnd {
	if !e.Ran.Equal(ran) {
		e = RunEnd{Ran: ran}
	}
	switch {
	case seen == spec.Yes:
		return RunEnd{Ran: ran, Seen: true}
	case seen == spec.No && e.None.IsZero():
		e.None, e.Last = now, now
	case seen == spec.No:
		e.Last = now
	}
	return e
}

// Crash gives the plan what it needs to tell a host crash from an exit: the
// machine's boot time, and for each exited session when skein last started it
// and whether the runtime saw it end since. An unread boot time or spool
// leaves the plan's rule as it was and says so (R5, R9). It returns what it
// knows of the ends of those runs, for the next Crash's Kept, and nil where it
// read none of them.
func Crash(w *plan.World, r Crashes) map[string]RunEnd {
	var dead []string
	for name, o := range w.Observed {
		if o.Dead {
			dead = append(dead, name)
		}
	}
	if len(dead) == 0 {
		return nil
	}
	boot, unread := r.Boot()
	if boot == nil {
		w.BootUnread = "the machine's boot time was not read"
		for _, u := range unread {
			if strings.HasPrefix(u, "boot time:") {
				w.BootUnread = u
			}
		}
		return nil
	}
	w.Boot = *boot
	log, err := r.Log()
	if err != nil {
		return nil
	}
	return observeRuns(w, r, log, dead)
}

// observeRuns puts on each dead agent when it last ran and, for a run from
// before the boot, whether its end was seen: as kept where that settles it,
// and otherwise from one read of the session ends since the earliest of the
// rest.
func observeRuns(w *plan.World, r Crashes, log RunLog, dead []string) map[string]RunEnd {
	ends := map[string]RunEnd{}
	var look []string
	var from time.Time
	for _, name := range dead {
		o := w.Observed[name]
		o.RanAt = log.Runs(name).Last
		if !o.RanAt.IsZero() && o.RanAt.Before(w.Boot) {
			ends[name] = r.Kept[name]
			if o.EndSeen = ends[name].of(o.RanAt); o.EndSeen == spec.Unread {
				look = append(look, name)
				if from.IsZero() || o.RanAt.Before(from) {
					from = o.RanAt
				}
			}
		}
		w.Observed[name] = o
	}
	if len(look) == 0 {
		return ends
	}
	rd, err := r.Spool(from)
	for _, name := range look {
		o := w.Observed[name]
		o.EndSeen = endSeen(rd, err, name, o.RanAt)
		w.Observed[name] = o
		ends[name] = ends[name].found(o.RanAt, r.Now, o.EndSeen)
	}
	return ends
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
