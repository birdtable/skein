package loop

// The work an on-demand agent that went down still holds, which the plan's
// [sweep] restart reads: what its folder holds unsaved, as last read. Neither
// its ticket nor an open pull request is asked of the forge, a query of the
// GitHub budget every agent on the machine shares (B-722).

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/plan"
)

// A Down is an on-demand agent that went down, and when its last run began.
type Down struct {
	plan.Agent
	RanAt time.Time
}

// observeLive puts on each on-demand agent that went down, and that nothing a
// person or a lead asked holds down, the live work it still holds (DownWork).
// Only work read as there starts it again. A folder not read is said to be so
// (LiveUnread), never taken as holding none (R5). An agent with no start on the log never went down. A
// log that can't be read, or a restart the roster turned off, asks nothing, so
// nothing restarts.
func (c *Crew) observeLive(ctx context.Context, w *plan.World, h Host) {
	if !w.Sweep.Restart {
		return
	}
	log, err := h.Log()
	if err != nil {
		return
	}
	var down []Down
	for _, a := range c.Agents {
		o := w.Observed[a.Name]
		if !c.mayRevive(a, o) {
			continue
		}
		if o.RanAt.IsZero() {
			o.RanAt = log.Runs(a.Name).Last
		}
		w.Observed[a.Name] = o
		if !o.RanAt.IsZero() {
			down = append(down, Down{Agent: a, RanAt: o.RanAt})
		}
	}
	if len(down) == 0 || c.DownWork == nil {
		return
	}
	work := c.DownWork(ctx, down)
	for _, a := range down {
		o := w.Observed[a.Name]
		switch s := work[a.Name]; {
		case s == nil:
			o.LiveUnread = "not read since its last run"
		case counted(s.Dirty) || counted(s.Unpushed):
			o.Live = s.Why
		case s.Dirty == nil || s.Unpushed == nil:
			o.LiveUnread = s.Why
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
