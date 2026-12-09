package loop

// How each agent's last run ended, which the plan's resume and crash rules
// read.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// observeEnds puts on each agent what the resume-or-fresh rule reads of its
// last run: whether skein asked it to stand down, which is
// from the log, and whether a clear changed its session. A log that can't
// be read says nothing of how it ended (R5).
func (c *Crew) observeEnds(ctx context.Context, w *plan.World, h Host) {
	log, err := h.Log()
	c.MarkTickets(ctx, w, log.Tickets())
	for name, o := range w.Observed {
		if err == nil {
			asked, finished := log.Ending(name)
			switch {
			case asked:
				o.Ended = plan.EndedAsked
			case finished, o.Dead && o.Exit != nil && *o.Exit == 0:
				o.Ended = plan.EndedOwn
			}
		}
		if err == nil {
			o.Unended = log.Runs(name).Unended
		}
		o.Cleared = h.Cleared(name)
		w.Observed[name] = o
	}
	w.Context = h.LastContext
}

// observeCrash gives the plan what it needs to tell a host crash from an exit:
// the machine's boot time, and for each exited session when skein
// last started it and whether the runtime saw it end since. An unread boot
// time or spool leaves the plan's rule as it was and says so (R5, R9).
func (c *Crew) observeCrash(w *plan.World, h Host) {
	var dead []string
	for name, o := range w.Observed {
		if o.Dead {
			dead = append(dead, name)
		}
	}
	if len(dead) == 0 {
		return
	}
	boot, unread := h.Boot()
	if boot == nil {
		w.BootUnread = "the machine's boot time was not read"
		for _, u := range unread {
			if len(u) > 10 && u[:10] == "boot time:" {
				w.BootUnread = u
			}
		}
		return
	}
	w.Boot = *boot
	log, err := h.Log()
	if err != nil {
		return
	}
	c.observeRuns(w, log, dead)
}

// observeRuns puts on each dead agent when it last ran and, for a run from
// before the boot, whether its end was seen.
func (c *Crew) observeRuns(w *plan.World, log Log, dead []string) {
	now := c.Now()
	var rd spec.SpoolRead
	var rdErr error
	var read bool
	for _, name := range dead {
		o := w.Observed[name]
		o.RanAt = log.Runs(name).Last
		if !o.RanAt.IsZero() && o.RanAt.Before(w.Boot) {
			if !read {
				read = true
				rd, rdErr = spoolBetween(c.Dirs.State, c.Roster.Project, earliest(log, dead, o.RanAt), now)
			}
			o.EndSeen = endSeen(rd, rdErr, name, o.RanAt)
		}
		w.Observed[name] = o
	}
}

// earliest is the earliest start any of agents has, from or before it, so
// the spool is read once.
func earliest(log Log, agents []string, from time.Time) time.Time {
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

// spoolBetween is project's spool from from to to under the state folder
// state, through the spool the build wired: one that is not wired is an
// error, so every end it would have held is unread (R5).
func spoolBetween(state, project string, from, to time.Time) (spec.SpoolRead, error) {
	src, err := spec.WiredEvents(state)
	if err != nil {
		return spec.SpoolRead{}, err
	}
	return src.Between(project, from, to)
}
