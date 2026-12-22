package loop

// How each agent's last run ended, which the plan's resume and crash rules
// read.

import (
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// observeEnds hands observe.Ends the round's reads.
func (c *Crew) observeEnds(w *plan.World, h Host) {
	observe.Ends(w, observe.Endings{
		Log:     func() (observe.EndLog, error) { return h.Log() },
		Cleared: h.Cleared,
		Context: h.LastContext,
	})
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
