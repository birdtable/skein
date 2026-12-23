package cmd

// What a park's --wait changes: the time it may take, and its hand-off to
// the Engine and the worker's park with it, so under load a park is given
// longer than its fixed 20 s, or says that its worker goes on.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/app/standdowns"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// argWait is a park's wait, in the Command's args, as a duration's text.
const argWait = "wait"

// argFor is what a park Command is for, ParkOptions.For.
const argFor = "for"

// within is how long o's park may take before it leaves the agent as it was.
func (o ParkOptions) within() time.Duration {
	if o.Wait > 0 {
		return o.Wait
	}
	return parkWithin
}

// parkLockFor is how long a park that may take within waits for the fleet's
// turn: a quarter of a long wait, never under 5 s and never over within.
func parkLockFor(within time.Duration) time.Duration {
	return min(within, max(5*time.Second, within/4))
}

// retryWith is a refused park's pointer to its wait, where o gave none.
func retryWith(o ParkOptions) string {
	if o.Wait > 0 {
		return ""
	}
	return "; --wait gives it longer"
}

// parkWaitArg is wait as the Command carries it: "" where the park has none.
func parkWaitArg(wait time.Duration) string {
	if wait <= 0 {
		return ""
	}
	return wait.String()
}

// parkOptionsFrom is park's options from a Command's args; a wait that does
// not read is none, and parkWithin stands.
func parkOptionsFrom(file string, args map[string]string) ParkOptions {
	wait, _ := time.ParseDuration(args[argWait]) //nolint:errcheck // absent or unreadable is no wait
	return ParkOptions{File: file, Name: args["agent"], Wait: max(wait, 0), For: args[argFor]}
}

// floorKey is the context's hand-off floor.
type floorKey struct{}

// handWaiting is ctx for a park's hand-off with a wait of its own: it ends
// with the wait, and the Engine's answer is waited for that long and
// enginecmd.Margin, where the usual bound is shorter. No wait leaves it.
func handWaiting(ctx context.Context, fl *crew, wait time.Duration) context.Context {
	if wait <= 0 {
		return ctx
	}
	fl.by = fleetNow().Add(wait)
	return context.WithValue(ctx, floorKey{}, min(wait+enginecmd.Margin, spec.EngineCommandHeld-spec.EngineCommandBound))
}

// handFloor is the least ctx's hand-off waits for the Engine's answer: zero
// where it has none.
func handFloor(ctx context.Context) time.Duration {
	d, _ := ctx.Value(floorKey{}).(time.Duration) //nolint:errcheck // absent is no floor
	return d
}

// parkedAt is the end of a park of a that closed it: its record, and the
// line that says it is parked.
func parkedAt(ctx context.Context, fl *crew, a plan.Agent, o ParkOptions) int {
	why := "paused at its prompt by " + callerOf(ctx) + ": no stand-down; its worktree and its conversation are kept"
	if age, unread := fl.UnreadFor(a); a.Asleep && unread {
		why = fmt.Sprintf("paused at its prompt by %s: its stand-down went unread for %s, so it was cleared; its worktree and its conversation are kept", callerOf(ctx), age.Round(time.Minute))
		_ = standdowns.Clear(ctx, fl.Dirs, fl.Roster.Project, a.Name) //nolint:errcheck // the park holds it down either way
		con.Info("%s", why)
	}
	logStopExit(ctx, fl, a.Name, parkedAction, why, nil)
	stop, stopped := holdsOf(fl.Dirs, fl.Roster.Project).PersonsStop(a.Name) //nolint:contextcheck // the holds' calls bound their own wait; the park closed it, and a stop's hold stands
	return o.ends(ctx, ui.Done(plan.ParkedSaid(a.Name, plan.NextStart(fl.World, a), stop, stopped)))
}

// quietApplied is applied's end, unsaid where quiet and the worker parked
// it: a refusal is said as ever.
func quietApplied(quiet bool, done spec.EngineApplied) int {
	if quiet && done.Code == 0 {
		return 0
	}
	return applied(done)
}
