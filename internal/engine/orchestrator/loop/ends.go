package loop

// How each agent's last run ended, which the plan's resume and crash rules
// read.

import (
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// observeEnds puts on each agent what the resume-or-fresh rule reads of its
// last run: whether skein asked it to stand down, which is
// from the log, and whether a clear changed its session. A log that can't
// be read says nothing of how it ended (R5).
func (c *Crew) observeEnds(w *plan.World, h Host) {
	log, err := h.Log()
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

// observeCrash hands observe.Crash the round's reads.
func (c *Crew) observeCrash(w *plan.World, h Host) {
	observe.Crash(w, observe.Crashes{
		Boot: h.Boot,
		Log:  func() (observe.RunLog, error) { return h.Log() },
		Spool: func(from time.Time) (spec.SpoolRead, error) {
			return spoolBetween(c.Dirs.State, c.Roster.Project, from, c.Now())
		},
	})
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
