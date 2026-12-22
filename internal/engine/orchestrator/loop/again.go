package loop

// Read before acting. A round acts on what it read at its start,
// and a command on the world the Engine's worker kept, up to KeptYoung old:
// an agent read idle then may have taken a turn since, and one read dead
// may have been resumed. So a park or a stand-down reads its one agent again
// just before it closes or asks anything: its session's record and whether
// its process lives, with no child process. A belief that read no longer
// bears leaves the agent as it is, and the next round reads it again. A
// wrong belief can delay skein; it never makes it act wrongly. A start and a
// restart read again as they launch (plan.Deps.Running).

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/plan"
)

// A Fresh is one agent read again just before an action on it.
type Fresh struct {
	// Live is whether one session tied to the agent runs, and State that
	// session's state as its record says.
	Live  bool
	State contract.State
	// Unread is what could not be read, "" where it was.
	Unread string
}

// ReadAgain reads agent a again, as o observed it, just before an action.
type ReadAgain func(ctx context.Context, a plan.Agent, o plan.Observed) Fresh

// LeftAsItWas begins the outcome of an action its read again did not bear:
// nothing was closed or asked.
const LeftAsItWas = "left as it was: "

// stillIdle is why the action done on a, which the crew read idle at its
// prompt, is not taken now: "" where reading a again bears it out, or where
// the crew reads nothing again (Again nil).
func (c *Crew) stillIdle(ctx context.Context, a plan.Agent, o plan.Observed, done string) string {
	if c.Again == nil {
		return ""
	}
	f := c.Again(ctx, a, o)
	switch {
	case f.Unread != "":
		return fmt.Sprintf("read again before it %s, %s could not be read: %s", done, a.Name, f.Unread)
	case !f.Live:
		return fmt.Sprintf("read again before it %s, no session of %s runs", done, a.Name)
	case f.State != contract.Idle:
		return fmt.Sprintf("read again before it %s, %s is %s, not idle at its prompt as the round read it", done, a.Name, f.State)
	}
	return ""
}

// stillDead is why the close of a's pane, which the crew read with its
// process exited, is not made now: "" where reading a again finds no
// session of it running, or where the crew reads nothing again.
func (c *Crew) stillDead(ctx context.Context, a plan.Agent, o plan.Observed) string {
	if c.Again == nil {
		return ""
	}
	f := c.Again(ctx, a, o)
	switch {
	case f.Unread != "":
		return fmt.Sprintf("read again before its pane was closed, %s could not be read: %s", a.Name, f.Unread)
	case f.Live && f.State.Running():
		return fmt.Sprintf("read again before its pane was closed, %s runs, %s: it was read with its process exited", a.Name, f.State)
	}
	return ""
}

// readFirst is why Sleep's step for a, as o read it, is not taken now: a
// pane closed only where a's process is still read as exited, and a
// stand-down asked, or an asked one closed, only where a is still idle at
// its prompt.
func (c *Crew) readFirst(ctx context.Context, a plan.Agent, o plan.Observed) string {
	switch {
	case o.Dead:
		return c.stillDead(ctx, a, o)
	case a.Stopped == "" && !a.Asleep:
		return c.stillIdle(ctx, a, o, "was asked to stand down")
	}
	return c.stillIdle(ctx, a, o, "was closed")
}
