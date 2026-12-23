package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// fleet start ends on how many agents it started, and on how many it left
// paused with the line that starts one. With none started it says so and why,
// never that the roster runs, exit 0, and the app is told the same.
//
// What it costs when this fails: after a stop that paused every agent a
// person starts the fleet, nothing starts, and skein says that it runs.
func TestAFleetStartSaysWhoStaysPaused(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	const second = "\n[[agent]]\nname = \"tester\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"tester\"\n"
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name, roster string
		paused       []string
		starts       int
		says         string
	}{
		{"all paused", parkRoster + second, []string{"builder", "tester"}, 0, "nothing was started: 2 agents are paused; skein agent start NAME starts one"},
		{"one paused, one started", parkRoster + second, []string{"tester"}, 1, "started 1; 1 agent is paused; skein agent start NAME starts one"},
		{"none paused", parkRoster, nil, 1, "started 1; the roster runs"},
	} {
		for _, byApp := range []bool{false, true} {
			name := c.name
			if byApp {
				name += ", by the app"
			}
			t.Run(name, func(t *testing.T) {
				p, _ := enginedOver(t, c.roster, nil)
				p.worktree(t, "tester")
				for _, a := range c.paused {
					if err := holdsOf(envDirs(t), "acme").HoldParked(t.Context(), a, "operator", "", fleetNow()); err != nil {
						t.Fatal(err)
					}
				}
				was := ui.SwapOutcomes(nil)
				t.Cleanup(func() { ui.SwapOutcomes(was) })
				var out string
				var code int
				var did tui.Did
				up := func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }
				if byApp {
					hand := appHand{run: func(context.Context, []string, time.Duration) (string, string, int, error) {
						out, code = capture(t, up)
						return out, "", code, nil
					}}
					did = hand.Run(t.Context(), []string{"fleet", "start"})
				} else {
					out, code = capture(t, up)
				}
				if code != 0 || len(p.starts()) != c.starts || !strings.Contains(out, c.says) || byApp && (!did.OK || did.Says != c.says) {
					t.Errorf("exit %d, starts %v, the app is told %+v; want %d started, saying %q:\n%s", code, p.starts(), did, c.starts, c.says, out)
				}
				var told []string // what --json lists
				for _, o := range ui.Outcomes() {
					if o.Result == ui.ResultParked {
						told = append(told, o.Name)
					}
				}
				if slices.Sort(told); !slices.Equal(told, c.paused) {
					t.Errorf("--json is told %v are paused, not %v", told, c.paused)
				}
				if c.starts == 0 && strings.Contains(out, "the roster runs") {
					t.Errorf("with none started it says the roster runs:\n%s", out)
				}
			})
		}
	}
}

// The app counts the paused agents of a fleet as all a start would leave only
// where a start would start none: one held by a person's stop, one off until
// asked for and one never started are each started by it.
//
// What it costs when this fails: the app says a start starts nobody where it
// would start one, or offers one that starts nobody as if it did.
func TestTheAppKnowsWhereAStartStartsNone(t *testing.T) {
	t.Parallel()
	off := func(name, desired string) api.Agent {
		return api.Agent{Name: name, State: string(contract.NotStarted), Desired: desired}
	}
	paused := plan.Stop{Reason: plan.Parked}
	for name, c := range map[string]struct {
		agents []api.Agent
		holds  map[string]plan.Stop
		want   int
	}{
		"all paused":                 {[]api.Agent{off("a", ""), off("b", "")}, map[string]plan.Stop{"a": paused, "b": paused}, 2},
		"the rest on demand, asleep": {[]api.Agent{off("a", ""), off("b", "on demand"), off("c", "")}, map[string]plan.Stop{"a": paused, "c": {Reason: plan.Asleep}}, 1},
		"one never started":          {[]api.Agent{off("a", ""), off("b", "")}, map[string]plan.Stop{"a": paused}, 0},
		"one off until asked for":    {[]api.Agent{off("a", ""), off("b", "")}, map[string]plan.Stop{"a": paused, "b": {Reason: plan.Asleep, For: plan.NotAsked}}, 0},
		"one a person stopped":       {[]api.Agent{off("a", ""), off("b", "")}, map[string]plan.Stop{"a": paused, "b": {}}, 0},
	} {
		if got := onlyPaused(c.agents, c.holds); got != c.want {
			t.Errorf("%s: %d, not %d", name, got, c.want)
		}
	}
}
