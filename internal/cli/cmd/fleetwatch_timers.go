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
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/watch"
)

// The sources of a worker's timers, each replacing its own alone.
const (
	fromPlan   = "plan"
	fromWatch  = "watch"
	fromPrune  = "prune"
	fromAnchor = "anchor"
	fromRetry  = "retry"
	fromAudit  = "audit"
	fromNudge  = "nudge"
)

// watchRetry is how long after a round that read nothing it is made again,
// doubled for each such round before it with none that read, retryMost at the
// most.
var watchRetry = plan.Floor //nolint:gochecknoglobals // a test's, as watchGap

// retryMost is the longest a round that read nothing waits to be made again.
const retryMost = 10 * time.Minute

// workerClocks are a worker's timers and what sets them.
type workerClocks struct {
	timers  *loop.Timers
	silence loop.Silence
	// after is [engine] silence_read as the last round read it, which the
	// stream's goroutine reads too
	after *atomic.Int64
	// stall is [notify] stall_after, as after is
	stall  *atomic.Int64
	turns  *begunTurns
	audit  *loop.Audit   // of the events, against what claude's list says
	every  time.Duration // [engine] audit_read as the last round read it
	anchor func(*crew)
	unread int      // the rounds since the last that read, one after another
	onDisk []string // the starts the last round queued on the disk floor
	nudges nudgedAt // the agents whose hook was nudged for notes still held
}

// newClocks is fl's worker's timers, none set.
func newClocks(ctx context.Context, fl *crew) *workerClocks {
	c := &workerClocks{timers: loop.NewTimers(), after: &atomic.Int64{}, stall: &atomic.Int64{}, audit: loop.NewAudit(), turns: fl.turns, nudges: nudgedAt{}}
	c.silence = loop.Silence{Timers: c.timers, After: func() time.Duration { return time.Duration(c.after.Load()) }}
	c.anchor = anchorsWith(ctx, func(at time.Time) { c.keepUp(fromAnchor, at) })
	c.settings(fl)
	return c
}

// settings takes what the stream's goroutine reads of machine.toml.
func (c *workerClocks) settings(fl *crew) {
	m := machineOf(fl.Tree.Machine)
	stall, _ := m.Notify.Durations()
	c.after.Store(int64(m.Engine.SilenceReads()))
	c.stall.Store(int64(stall))
}

// heard is a move of an agent's on the Engine's stream, which reads nothing:
// an event that says its agent works puts off its silence read and its
// stall, a turn's start is put on the kept reading, and the audit believes each. A close or a park is its session's
// end, which a launcher's close may leave the session no time to tell.
func (c *workerClocks) heard(m spec.Moved) {
	now := time.Now()
	switch m.Table {
	case "":
		c.audit.Lost(now)
		return
	case spec.MovedLedger:
		c.audit.Heard(m.Agent, spec.SpoolSessionEnd, "", now)
		return
	}
	at := m.At
	if at.IsZero() {
		at = now
	}
	c.turns.heard(m, at)
	c.audit.Heard(m.Agent, m.What, m.Source, at)
	c.silence.Heard(m.Agent, m.What, now)
	if loop.Works(m.What) {
		c.timers.Later(fromWatch, spec.Clocked{Agent: m.Agent, Rule: spec.ClockSilence, At: now.Add(time.Duration(c.stall.Load())), Why: m.Agent + " " + watch.StallWhy})
	}
}

// set puts the timers of fl's round for wake in place of the last's: its
// plan's, its findings', and the silence of each agent it read, from began
// on. An agent whose state it could not read keeps its timers, and what woke
// a round that read none is tried again.
func (c *workerClocks) set(ctx context.Context, fl *crew, wake plan.Wake, p plan.Plan, found fleet, began time.Time) {
	c.settings(fl)
	var unread []string
	for _, a := range fl.report.Agents {
		if contract.State(a.State) == contract.Unknown {
			unread = append(unread, a.Name)
		}
		if fl.readNow(a.Name) {
			c.silence.Read(a.Name, contract.State(a.State), found.heard[a.Name], began)
		}
	}
	c.timers.SetRead(fromPlan, began, unread, p.Clocks())
	c.timers.SetRead(fromWatch, began, unread, found.clocks)
	if p.NoList != "" {
		c.again(wake)
		return
	}
	c.answered()
	c.audited(ctx, fl, began)
}

// audited gives the audit what claude's list said of each agent fl's round
// read, from began on: all of them, in a round of the whole fleet begun once
// one was owed. Each miss is a line of the ledger, since the count ends with
// the worker.
func (c *workerClocks) audited(ctx context.Context, fl *crew, began time.Time) {
	c.every = machineOf(fl.Tree.Machine).Engine.AuditReads()
	if EngineStream == nil {
		c.every = 0 // nothing tells this worker of an event
	}
	owed := len(fl.of) == 0 && c.audit.Owed(c.every, began)
	live := false
	var names []string
	for _, a := range fl.report.Agents {
		names = append(names, a.Name)
		live = live || contract.State(a.State).Running()
		if !fl.readNow(a.Name) {
			continue
		}
		if missed := c.audit.Read(a.Name, a.says, began, owed); missed != "" {
			_ = ledger.AppendDone(ctx, fl.Dirs, ledger.Line{Project: fl.Roster.Project, Agent: a.Name, Action: ledger.Missed, Reason: "no " + missed + " event told of it: the audit found it otherwise", By: fl.By}) //nolint:errcheck // a lost line is lost; the count is told all the same
		}
	}
	if owed {
		c.audit.Ran(began)
	}
	c.audit.Keep(names)
	c.timers.Set(fromAudit, nil, c.audit.Due(live, c.every, time.Now()))
}

// found is what the audits found, nil where none is made.
func (c *workerClocks) found() *spec.EngineAudit {
	if c.every <= 0 {
		return nil
	}
	return c.audit.Told()
}

// answered is that a round read what it was to: nothing is to be made again.
func (c *workerClocks) answered() {
	c.unread = 0
	c.timers.Set(fromRetry, nil, nil)
}

// again has the round for wake made again later: it read nothing, and the
// timer that woke it is spent. It is of the whole fleet, as any round after
// one that left something unread, so one timer stands for them all.
func (c *workerClocks) again(wake plan.Wake) {
	wait := watchRetry
	for range c.unread {
		wait = min(2*wait, retryMost)
	}
	c.unread++
	c.timers.Set(fromRetry, nil, []spec.Clocked{{Rule: spec.ClockRetry, At: time.Now().Add(wait), Why: wake.Why}})
}

// pruned keeps what the round that ended queued on the disk floor, and sets
// the prune's next look.
func (c *workerClocks) pruned(onDisk []string, next time.Time) {
	c.onDisk = onDisk
	c.keepUp(fromPrune, next)
}

// upkeep runs the prunes and the chain's anchoring, each where it is due, for
// a timer of theirs, and is false for any other event. It runs between
// rounds, on their goroutine.
func (c *workerClocks) upkeep(ctx context.Context, fl *crew, e plan.Event, bg *beside.Runner) bool {
	if e.What != spec.ClockUpkeep {
		return false
	}
	pruneClosed(ctx, fl, bg)
	c.pruned(c.onDisk, pruneRound(ctx, fl, c.onDisk, bg))
	c.anchor(fl)
	return true
}

// keepUp sets source's one timer.
func (c *workerClocks) keepUp(source string, at time.Time) {
	c.timers.Set(source, nil, []spec.Clocked{{Rule: spec.ClockUpkeep, Ref: source, At: at, Why: "the " + source + " is due"}})
}
