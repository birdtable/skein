package cmd

// The timers of a fleet's worker: one for each rule on a clock and each
// agent, set again as each round ends from what it read, so the first round
// after the Engine's start sets them from the record. One that comes due
// starts a round of its own agent; the prune's and the chain's run their own
// work, and no round.

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// The sources of a worker's timers, each replacing its own alone.
const (
	fromPlan   = "plan"
	fromWatch  = "watch"
	fromPrune  = "prune"
	fromAnchor = "anchor"
)

// workerClocks are a worker's timers and what sets them.
type workerClocks struct {
	timers  *loop.Timers
	silence loop.Silence
	// after is [engine] silence_read as the last round read it, which the
	// stream's goroutine reads too
	after  *atomic.Int64
	anchor func(*crew)
	onDisk []string // the starts the last round queued on the disk floor
}

// newClocks is fl's worker's timers, none set.
func newClocks(ctx context.Context, fl *crew) *workerClocks {
	c := &workerClocks{timers: loop.NewTimers(), after: &atomic.Int64{}}
	c.silence = loop.Silence{Timers: c.timers, After: func() time.Duration { return time.Duration(c.after.Load()) }}
	c.anchor = anchorsWith(ctx, func(at time.Time) { c.keepUp(fromAnchor, at) })
	c.after.Store(int64(machineOf(fl.Tree.Machine).Engine.SilenceReads()))
	return c
}

// heard is an event on the Engine's stream.
func (c *workerClocks) heard(m spec.Moved) { c.silence.Heard(m.Agent, m.What, time.Now()) }

// set puts the timers of a round of fl in place of the last's: its plan's,
// its findings', and the silence of each agent it read, from began on.
func (c *workerClocks) set(fl *crew, p plan.Plan, found fleet, began time.Time) {
	c.after.Store(int64(machineOf(fl.Tree.Machine).Engine.SilenceReads()))
	c.timers.Set(fromPlan, nil, p.Clocks())
	c.timers.Set(fromWatch, nil, found.clocks)
	for _, a := range fl.report.Agents {
		if fl.readNow(a.Name) {
			c.silence.Read(a.Name, contract.State(a.State), found.heard[a.Name], began)
		}
	}
}

// pruned keeps what the round that ended queued on the disk floor, and sets
// the prune's next look.
func (c *workerClocks) pruned(onDisk []string, next time.Time) {
	c.onDisk = onDisk
	c.keepUp(fromPrune, next)
}

// upkeep runs the prune and the chain's anchoring, each where it is due, for
// a timer of theirs, and is false for any other event. It runs between
// rounds, on their goroutine.
func (c *workerClocks) upkeep(ctx context.Context, fl *crew, e plan.Event, bg *beside.Runner) bool {
	if e.What != spec.ClockUpkeep {
		return false
	}
	c.pruned(c.onDisk, pruneRound(ctx, fl, c.onDisk, bg))
	c.anchor(fl)
	return true
}

// keepUp sets source's one timer.
func (c *workerClocks) keepUp(source string, at time.Time) {
	c.timers.Set(source, nil, []spec.Clocked{{Rule: spec.ClockUpkeep, Ref: source, At: at, Why: "the " + source + " is due"}})
}
