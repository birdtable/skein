package loop

// The work an on-demand agent that went down still holds, which the plan's
// [sweep] restart reads: its open ticket, by the forge's own state, or what
// its folder holds unsaved. An open pull request alone is not read: the end
// of its CI run reaches whoever pushed it by a note, which wakes it.

import (
	"context"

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
	names := make([]string, len(down))
	for i, a := range down {
		names[i] = a.Name
	}
	open := log.Tickets()(ctx, names)
	for _, a := range down {
		o := w.Observed[a.Name]
		if o.RanAt.IsZero() {
			o.RanAt = log.Runs(a.Name).Last
		}
		switch t := open[a.Name]; {
		case t.Open != "":
			o.Live = "its ticket " + t.Open + " is open"
		case c.Stand != nil:
			if dir := c.Stand.Dir(a); dir != "" {
				// only work read as there: an unread folder is no live
				// work, though it holds a stop (R3, R5)
				if why, st := c.Stand.Unsaved(ctx, dir, false); counted(st.Dirty) || counted(st.Unpushed) {
					o.Live = why
				}
			}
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
