package loop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
)

// Unparkable is why a can't be parked now, "" when it can: only a session
// skein's launcher holds, idle at its prompt, read from the runtime's list.
func (c *Crew) Unparkable(a plan.Agent) string {
	why, _ := c.unparkable(a)
	return why
}

// NotIdle is whether a can't be parked now because its session is mid turn
// or waits for an answer: a park asked again once it is idle would close it.
func (c *Crew) NotIdle(a plan.Agent) bool {
	_, busy := c.unparkable(a)
	return busy
}

// unparkable is Unparkable and NotIdle, read together.
func (c *Crew) unparkable(a plan.Agent) (why string, busy bool) {
	o := c.World.Observed[a.Name]
	_, unread := c.UnreadFor(a)
	switch {
	case c.World.NoList != "":
		return c.Stand.ListUnread(a.Name, c.World.NoList), false
	case o.Dead:
		return fmt.Sprintf("%s's process has exited: there is nothing to pause. %s closes its pane", a.Name, names.Expand(names.Tool+" {stop} "+a.Name+"")), false
	case !o.Held && o.State.Running():
		return c.Stand.Outside(a.Name), false
	case !o.Held:
		return a.Name + " is not running", false
	case a.Asleep && !unread:
		return a.Name + " is left running: it was asked to stand down, and a pause would cut that short", false
	case o.State == contract.Idle:
		return "", false
	case o.State == "" || o.State == contract.Unknown:
		return fmt.Sprintf("%s is left running: its state is unknown, so whether it is at its prompt is not known: %s", a.Name, o.Why), false
	}
	return fmt.Sprintf("%s is left running: it is %s, not idle at its prompt. A pause never closes a session mid turn", a.Name, o.State), true
}

// UnreadFor is how long a's stand-down has waited, and whether that is past
// the roster's standdown_unread_after: an agent idle at its prompt takes no
// turn, so its hook never reads it. One with no time is never old.
func (c *Crew) UnreadFor(a plan.Agent) (time.Duration, bool) {
	limit, ok := c.Roster.StandDownUnreadLimit()
	if !ok || a.AsleepAt.IsZero() || c.World.Observed[a.Name].State != contract.Idle {
		return 0, false
	}
	age := c.Now().Sub(a.AsleepAt)
	return age, age >= limit
}

// Park is a round's park of a, for the start act names or for its own link
// to Remote Control: the hold,
// then the close and its line, one act of ctx's step, in the round that
// planned it. A failed close lets the hold go, and it runs on.
func (c *Crew) Park(ctx context.Context, a plan.Agent, act plan.Action, o plan.Observed) (string, error) {
	if why := c.stillIdle(ctx, a, o, "was paused"); why != "" {
		return LeftAsItWas + why, nil
	}
	holds, whom, did := c.Stand.Holds(), "made room: "+strings.TrimSuffix(act.Reason, ": pauses it to make room"), "paused to make room"
	if act.Relinks {
		whom, did = plan.RelinkHold, "paused "+plan.RelinkHold
	}
	if err := step.Act(ctx, func(ctx context.Context) error {
		if err := holds.HoldParked(ctx, a.Name, plan.BySkein, whom, c.Now()); err != nil {
			return fmt.Errorf("holding it paused: %w", err)
		}
		if err := c.Launcher.Close(ctx, o.Handle, time.Second); err != nil {
			_ = holds.LetGo(ctx, a.Name) //nolint:errcheck // the close's failure is what is said
			return fmt.Errorf("closing it: %w", err)
		}
		c.Stand.Log(ctx, a.Name, Parked, "paused: "+act.Reason, nil)
		return nil
	}); err != nil {
		return "", err
	}
	c.Stand.Gone(a.Name)
	return did, nil
}

// ParkAtPrompt holds a parked and closes it at its prompt, in the fleet's
// turn, which the caller holds, by by and for whom ("" for a park asked by
// name). reread reads what runs again just before
// the close, since a note may have given it a turn since the first read,
// bounded by within. It returns why it was refused, said, or why it failed;
// neither once it is closed. A hold that could not be written is NotHeld,
// and nothing was closed.
func (c *Crew) ParkAtPrompt(ctx context.Context, a plan.Agent, by, whom string, reread func(context.Context), within time.Duration) (string, error) {
	holds := c.Stand.Holds()
	if err := holds.HoldParked(ctx, a.Name, by, whom, c.Now()); err != nil {
		return "", NotHeld{fmt.Errorf("could not hold %s paused, so nothing was closed: %w", a.Name, err)}
	}
	reread(ctx)
	if why := c.Unparkable(a); why != "" || ctx.Err() != nil {
		_ = holds.LetGo(ctx, a.Name) //nolint:errcheck // it runs on, and a hold left keeps it down only once it ends
		if why == "" {
			why = a.Name + " is not paused, and is left as it was: reading what runs took past " + within.String()
		}
		return why, nil
	}
	if err := c.Launcher.Close(context.WithoutCancel(ctx), c.World.Observed[a.Name].Handle, time.Second); err != nil {
		_ = holds.LetGo(ctx, a.Name) //nolint:errcheck // the close's failure is what is said
		return "", fmt.Errorf("could not close %s: %w", a.Name, err)
	}
	c.Stand.Gone(a.Name)
	return "", nil
}

// ParkForNotes parks name, idle at its prompt with notes its hook did not
// take, so the fleet's next round resumes it with them: what was
// done, and whether it was. Never one a person is with, nor one mid turn.
func (c *Crew) ParkForNotes(ctx context.Context, name string, reread func(context.Context), within time.Duration) (string, bool) {
	a := plan.Named(c.Agents, name)
	if a.WithYou != "" || c.Unparkable(a) != "" {
		return "", false
	}
	if refused, err := c.ParkAtPrompt(ctx, a, plan.BySkein, "", reread, within); err != nil || refused != "" {
		return "", false
	}
	why := "paused at its prompt by " + plan.BySkein + " for the notes its hook did not take: its conversation and its worktree are kept, and the fleet's next round resumes it with them"
	c.Stand.Log(ctx, name, Parked, why, nil)
	return why, true
}

// NotHeld is a park whose hold could not be written, so nothing was closed.
type NotHeld struct{ error }

func (e NotHeld) Unwrap() error { return e.error }
