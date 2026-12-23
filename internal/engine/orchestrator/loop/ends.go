package loop

// How each agent's last run ended, which the plan's resume and crash rules
// read.

import (
	"maps"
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

// observeCrash hands observe.Crash the round's reads and what an earlier
// round kept of the ends, and returns what it now knows of them.
func (c *Crew) observeCrash(w *plan.World, h Host) map[string]observe.RunEnd {
	return observe.Crash(w, observe.Crashes{
		Boot: h.Boot,
		Log:  func() (observe.RunLog, error) { return h.Log() },
		Spool: func(from time.Time) (spec.SpoolRead, error) {
			return endsBetween(c.Dirs.State, c.Roster.Project, from, c.now())
		},
		Kept: c.keptEnds(),
		Now:  c.now(),
	})
}

// crashEnds is the name a watch's round keeps what it knows of the ends of
// runs from before the boot under, beside the world it read.
const crashEnds = "crash-ends.json"

// keptEnds is what the fleet's watch last kept of those ends, by agent: none
// where it kept none or that can't be read, and each is then looked for.
func (c *Crew) keptEnds() map[string]observe.RunEnd {
	var ends map[string]observe.RunEnd
	if c.Roster == nil {
		return nil
	}
	m, err := spec.WiredMeasures(c.Dirs.Cache)
	if err != nil || m.ReadMeasure(c.Roster.Project, crashEnds, &ends) != nil {
		return nil
	}
	return ends
}

// keepEnds keeps ends, those of a whole read by the fleet's watch, for its
// next round, for one after the Engine starts again and for a send. A
// command's read writes nothing. Ends not kept are looked for again.
func (c *Crew) keepEnds(ends map[string]observe.RunEnd) {
	if !c.Watching || ends == nil || maps.EqualFunc(ends, c.keptEnds(), observe.RunEnd.Equal) {
		return
	}
	if m, err := spec.WiredMeasures(c.Dirs.Cache); err == nil {
		_ = m.KeepMeasure(c.Roster.Project, crashEnds, ends) //nolint:errcheck // the next round looks again, as with none kept
	}
}

// endsBetween is project's session ends from from to to under the state
// folder state, through the spool the build wired: one that is not wired is
// an error, so every end it would have held is unread (R5). It asks for that
// kind alone: from can be weeks back, and every live read asks.
func endsBetween(state, project string, from, to time.Time) (spec.SpoolRead, error) {
	src, err := spec.WiredEvents(state)
	if err != nil {
		return spec.SpoolRead{}, err
	}
	return spec.ReadKind(src, project, spec.SpoolSessionEnd, from, to)
}
