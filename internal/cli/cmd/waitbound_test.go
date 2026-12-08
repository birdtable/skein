package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// holdingDoor is a door whose Applied holds for its whole wait where the
// worker has not said it is done, as the Engine's long poll does: in a
// synctest bubble, the wait passes on the bubble's clock.
type holdingDoor struct{ *fakeDoor }

func (h holdingDoor) Applied(ctx context.Context, id string, wait time.Duration) (spec.EngineApplied, bool, error) {
	a, done, err := h.fakeDoor.Applied(ctx, id, wait)
	if err == nil && !done {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
	return a, done, err
}

// runRoster is acme with room for one more.
const runRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[agents]
hub = { kind = "lead", repo = "me/acme" }
`

// A command with --wait ends by the end of it and enginecmd.Margin, not ready,
// where the Engine took its Command and never says it is done: stop
// NAME's ask and its close, stop --all's close, and run's try. The
// control: a wait longer than the Engine's own bound for a Command waits
// that bound, and no longer.
//
// What it costs when this fails: stop --wait 20s, on an Engine whose worker
// took the stop and is stuck, holds the person five minutes past the wait
// they gave.
func TestAWaitBoundsTheHandOffToTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	asked := strings.Join([]string{askedIt, "11111111-1111-4111-8111-111111111110", "n1", "operator"}, "\n")
	never := func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }
	teamAsk := func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Args[argStep] == stepClose {
			return spec.EngineApplied{}, false
		}
		return spec.EngineApplied{Actions: []spec.EngineAction{
			{Action: "builder is not running", Outcome: spec.EngineActionDone, Reason: "builder\n" + askGone},
			{Action: "asked hub to stand down", Outcome: spec.EngineActionDone, Reason: "hub\n" + asked},
		}}, true
	}
	const wait = 20 * time.Second
	// run's signal handling starts the runtime's signal goroutine on its
	// first use, which must not be inside a bubble
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	signal.Stop(sig)
	for _, tc := range []struct { //nolint:paralleltest // serial: each case swaps EngineDoor
		name, roster, says string
		door               *fakeDoor
		wait, within       time.Duration
		run                func(file string, wait time.Duration) int
	}{
		{"stop's ask", stopRoster, "the Engine took this and has not said it is done", &fakeDoor{applied: never}, wait, wait + enginecmd.Margin,
			func(f string, w time.Duration) int { return Stop(StopOptions{File: f, Name: "builder", Wait: w}) }},
		{"stop's close", stopRoster, "the Engine took this and has not said it is done", agentStopDoor(asked, func() (spec.EngineApplied, bool) { return spec.EngineApplied{}, false }), wait, wait + enginecmd.Margin,
			func(f string, w time.Duration) int { return Stop(StopOptions{File: f, Name: "builder", Wait: w}) }},
		{"stop --all's close", fmt.Sprintf(twoAgents, 2), "the Engine took its close and has not said it is done", &fakeDoor{applied: teamAsk}, wait, wait + enginecmd.Margin,
			func(f string, w time.Duration) int { return Stop(StopOptions{File: f, All: true, Wait: w}) }},
		{"run's try", runRoster, "the Engine took this and has not said it is done", &fakeDoor{upAt: 1, applied: never}, wait, wait + enginecmd.Margin,
			func(f string, w time.Duration) int {
				return Run(RunOptions{File: f, Kind: "builder", Task: "list callers", Wait: w})
			}},
		{"the control: a longer wait", stopRoster, "the Engine took this and has not said it is done", &fakeDoor{applied: never}, 20 * time.Minute, enginecmd.Bound(1),
			func(f string, w time.Duration) int { return Stop(StopOptions{File: f, Name: "builder", Wait: w}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProject(t, tc.roster)
			dryRun(t, false)
			swap(t, &EngineDoor, func(string) spec.EngineDoor { return holdingDoor{tc.door} })
			var took time.Duration
			// capture stays outside the bubble, so its goroutine reading
			// the pipe never holds the bubble's clock (#3609)
			out, code := capture(t, func() int {
				var code int
				synctest.Test(t, func(*testing.T) {
					start := time.Now()
					code = tc.run(p.file, tc.wait)
					took = time.Since(start)
				})
				return code
			})
			if code != 4 || !strings.Contains(out, tc.says) || len(tc.door.sent) == 0 {
				t.Fatalf("exit %d after %d Commands, want 4 saying %q\n%s", code, len(tc.door.sent), tc.says, out)
			}
			if took > tc.within || took < tc.within-enginecmd.Margin {
				t.Errorf("--wait %s: ended after %s, want by %s", tc.wait, took, tc.within)
			}
		})
	}
}
