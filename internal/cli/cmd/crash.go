package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// observeCrash gives the plan what it needs to tell a host crash from an exit:
// the machine's boot time, and for each exited session when skein
// last started it and whether the runtime saw it end since. An unread boot
// time or spool leaves the plan's rule as it was and says so (R5, R9).
func (fl *crew) observeCrash(w *plan.World) {
	var dead []string
	for name, o := range w.Observed {
		if o.Dead {
			dead = append(dead, name)
		}
	}
	if len(dead) == 0 {
		return
	}
	info := machineInfo(fl.Dirs.State)
	if info.Boot == nil {
		w.BootUnread = "the machine's boot time was not read"
		for _, u := range info.Unread {
			if len(u) > 10 && u[:10] == "boot time:" {
				w.BootUnread = u
			}
		}
		return
	}
	w.Boot = *info.Boot
	lines, _, err := ledger.Read(fl.Dirs, fl.Roster.Project)
	if err != nil {
		return
	}
	now := fleetNow()
	var rd spool.Read
	var rdErr error
	var read bool
	for _, name := range dead {
		o := w.Observed[name]
		o.RanAt = ledger.LastRan(lines, name)
		if !o.RanAt.IsZero() && o.RanAt.Before(w.Boot) {
			if !read {
				// One read from the earliest start any of them has.
				read = true
				from := o.RanAt
				for _, n := range dead {
					if t := ledger.LastRan(lines, n); !t.IsZero() && t.Before(from) {
						from = t
					}
				}
				rd, rdErr = spool.Between(fl.Dirs, fl.Roster.Project, from, now)
			}
			o.EndSeen = endSeen(rd, rdErr, name, o.RanAt)
		}
		w.Observed[name] = o
	}
}

// endSeen is whether the spool holds a session.end of agent after at.
func endSeen(rd spool.Read, err error, agent string, at time.Time) spec.Tri {
	if err != nil || len(rd.Unread) > 0 {
		return spec.Unread
	}
	for _, e := range rd.Of(agent) {
		if e.Kind == spool.SessionEnd && e.TS.After(at) {
			return spec.Yes
		}
	}
	return spec.No
}
