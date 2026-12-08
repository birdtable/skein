package loop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/plan"
)

// Unparkable is why a can't be parked now, "" when it can: only a session
// skein's launcher holds, idle at its prompt, read from the runtime's list.
func (c *Crew) Unparkable(a plan.Agent) string {
	o := c.World.Observed[a.Name]
	_, unread := c.UnreadFor(a)
	switch {
	case c.World.NoList != "":
		return c.Stand.ListUnread(a.Name, c.World.NoList)
	case o.Dead:
		return fmt.Sprintf("%s's process has exited: there is nothing to park. %s closes its pane", a.Name, names.Expand(names.Tool+" {stop} "+a.Name+" --apply"))
	case !o.Held && o.State.Running():
		return c.Stand.Outside(a.Name)
	case !o.Held:
		return a.Name + " is not running"
	case a.Asleep && !unread:
		return a.Name + " is left running: it was asked to stand down, and a park would cut that short"
	case o.State == contract.Idle:
		return ""
	case o.State == "" || o.State == contract.Unknown:
		return fmt.Sprintf("%s is left running: its state is unknown, so whether it is at its prompt is not known: %s", a.Name, o.Why)
	}
	return fmt.Sprintf("%s is left running: it is %s, not idle at its prompt. A park never closes a session mid turn", a.Name, o.State)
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

// Park is a round's park of a, for the start act names: the hold,
// then the close, in the round that planned it. A failed close lets the hold
// go, and it runs on.
func (c *Crew) Park(ctx context.Context, a plan.Agent, act plan.Action, o plan.Observed) (string, error) {
	path, err := c.Stand.Holds()
	if err == nil {
		err = plan.HoldParked(path, a.Name, c.By, "made room: "+strings.TrimSuffix(act.Reason, ": parks it to make room"), c.Now()) //nolint:contextcheck // the holds file takes its own lock, bounded by plan.holdsWithin
	}
	if err != nil {
		return "", fmt.Errorf("holding it parked: %w", err)
	}
	if err := c.Launcher.Close(ctx, o.Handle, time.Second); err != nil {
		_ = plan.LetGo(path, a.Name) //nolint:errcheck,contextcheck // the close's failure is what is said; the holds file takes its own lock, bounded by plan.holdsWithin
		return "", fmt.Errorf("closing it: %w", err)
	}
	c.Stand.Gone(a.Name)
	c.Stand.Log(a.Name, Parked, "parked: "+act.Reason, nil)
	return "parked to make room", nil
}
