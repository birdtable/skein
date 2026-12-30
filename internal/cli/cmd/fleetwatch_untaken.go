package cmd

// The notes a round nudged an agent's hook for that its hook does not take:
// an idle session may not run it. A timer of the agent's own starts the round
// that pauses it at its prompt, and the pause starts the one that resumes it
// with the notes.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// nudgedAt is when each agent's hook was nudged for the notes it holds.
type nudgedAt map[string]time.Time

// nudged sets a timer for each agent a round's end nudged at now, which its
// count in after, and not in before, tells, and forgets one that holds
// nothing. With no hookWait no timer is set.
func (c *workerClocks) nudged(before, after map[string]int, now time.Time) {
	wait := hookWait()
	for name := range c.nudges {
		if after[name] == 0 {
			delete(c.nudges, name)
			c.timers.Set(fromNudge, []string{name}, nil)
		}
	}
	for name, n := range after {
		if wait <= 0 || n == 0 || before[name] == n {
			continue
		}
		c.nudges[name] = now
		c.timers.Set(fromNudge, []string{name}, []spec.Clocked{{Agent: name, Rule: spec.ClockUntaken, At: now.Add(wait), Why: name + "'s hook has not taken the notes held for it"}})
	}
}

// parkUntaken pauses each agent fl's round read idle whose hook has had
// hookWait to take its notes, in the round's turn. Only a note an
// agent or a person sent counts, since no other resumes it. An agent is
// paused once for a nudge, so a note no session takes makes no loop of it.
func (c *workerClocks) parkUntaken(ctx context.Context, fl *crew, p plan.Plan) {
	for name, at := range c.nudges {
		if !fl.readNow(name) || time.Since(at) < hookWait() || fl.World.Observed[name].State != contract.Idle {
			continue
		}
		if a, _ := actionFor(p, name); a.Acts() || fl.Counted(ctx, plan.Agent{Name: name, OnDemand: true}).Held == 0 {
			continue
		}
		if done, ok := fl.ParkForNotes(ctx, name, fl.read, parkWithin); ok {
			delete(c.nudges, name)
			fl.out().Info("%s %s", name, done)
		}
	}
}
