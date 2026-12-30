package loop

// The work an on-demand agent that went down still holds, which the plan's
// [sweep] restart reads: what its folder holds unsaved. Neither its ticket
// nor an open pull request is asked of the forge, a query of the GitHub
// budget every agent on the machine shares (B-722).

import (
	"context"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/plan"
)

// observeLive puts on each on-demand agent that is down, and that nothing a
// person or a lead asked holds down, the live work it still holds. A log
// that can't be read, or a restart the roster turned off, reads nothing, so
// nothing restarts (R5).
func (c *Crew) observeLive(ctx context.Context, w *plan.World, h Host) {
	if !w.Sweep.Restart {
		return
	}
	log, err := h.Log()
	if err != nil {
		return
	}
	var down []plan.Agent
	for _, a := range c.Agents {
		o := w.Observed[a.Name]
		if c.mayRevive(a, o) {
			down = append(down, a)
		}
	}
	if len(down) == 0 {
		return
	}
	// the folders read longest ago, those never read first, have this
	// read's turns (live_kept.go)
	dirs := map[string]string{}
	if c.Stand != nil {
		for _, a := range down {
			dirs[a.Name] = c.Stand.Dir(a)
		}
		at := c.Lived.readAt(slices.Collect(maps.Values(dirs)))
		slices.SortStableFunc(down, func(a, b plan.Agent) int {
			return at[dirs[a.Name]].Compare(at[dirs[b.Name]])
		})
	}
	left := liveAnew
	for _, a := range down {
		o := w.Observed[a.Name]
		if o.RanAt.IsZero() {
			o.RanAt = log.Runs(a.Name).Last
		}
		if dir := dirs[a.Name]; dir != "" {
			o.Live = c.liveIn(ctx, dir, o.RanAt, &left)
		}
		w.Observed[a.Name] = o
	}
}

// mayRevive is an on-demand agent down, by a crash or its own exit, that no
// stop, park or stand-down holds down.
func (c *Crew) mayRevive(a plan.Agent, o plan.Observed) bool {
	if !a.OnDemand || a.Instance || a.Adopted || a.Asleep || a.Parked || a.Stopped != "" {
		return false
	}
	if o.Held && !o.Dead {
		return false
	}
	return o.Ended != plan.EndedAsked
}

// counted is a count read and above 0.
func counted(n *int) bool { return n != nil && *n > 0 }
