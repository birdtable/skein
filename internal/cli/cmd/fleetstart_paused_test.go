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
// never that the roster runs, exit 0. The app, which runs it with --json, is
// told so in the closing words it reads.
//
// What it costs when this fails: after a stop that paused every agent a
// person starts the fleet, nothing starts, and skein says that it runs.
func TestAFleetStartSaysWhoStaysPaused(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	const second = "\n[[agent]]\nname = \"tester\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"tester\"\n"
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name, roster string
		paused       []string
		starts       int
		says, app    string
	}{
		{"all paused", parkRoster + second, []string{"builder", "tester"}, 0, "nothing was started: 2 agents are paused; skein agent start NAME starts one.  1 warning", "nothing was started: 2 agents are paused; skein agent start NAME starts one"},
		{"one paused, one started", parkRoster + second, []string{"tester"}, 1, "1 started. 1 agent is paused; skein agent start NAME starts one.  4 warnings", "started 1; 1 agent is paused; skein agent start NAME starts one"},
		{"none paused", parkRoster, nil, 1, "1 started.  4 warnings", "started 1; the roster runs"},
	} {
		for _, byApp := range []bool{false, true} {
			name, says := c.name, c.says
			if byApp {
				name, says = name+", by the app", c.app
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
					hand := appHand{run: func(_ context.Context, args []string, _ time.Duration) (string, string, int, error) {
						defer func(was bool) { ui.Run.JSON = was }(ui.Run.JSON)
						ui.Run.JSON = slices.Contains(args, "--json")
						out, code = capture(t, up)
						return "", out, code, nil // --json says its lines on stderr
					}}
					did = hand.Run(t.Context(), []string{"fleet", "start"})
				} else {
					out, code = capture(t, up)
				}
				if code != 0 || len(p.starts()) != c.starts || !strings.Contains(out, says) || byApp && (!did.OK || did.Says != says) {
					t.Errorf("exit %d, starts %v, the app is told %+v; want %d started, saying %q:\n%s", code, p.starts(), did, c.starts, says, out)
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
		"an Engine stop paused one":  {[]api.Agent{off("a", ""), off("b", "on demand")}, map[string]plan.Stop{"a": paused, "b": {Reason: plan.Parked, For: plan.EngineStop}}, 0},
		"one asked back":             {[]api.Agent{off("a", ""), off("b", "")}, map[string]plan.Stop{"a": paused, "b": {Reason: plan.Parked, For: plan.AskedBack}}, 0},
		"one a person stopped":       {[]api.Agent{off("a", ""), off("b", "")}, map[string]plan.Stop{"a": paused, "b": {}}, 0},
	} {
		if got := onlyPaused(c.agents, c.holds); got != c.want {
			t.Errorf("%s: %d, not %d", name, got, c.want)
		}
	}
}

// A lead a person paused or stopped is named with the queued agents behind it.
// One skein put away, one that runs, and a queued agent a guard holds are not:
// those start by themselves, or are with what needs a person.
//
// What it costs when this fails: the app says an agent starts by itself while
// it waits for a lead nobody starts, or sends a person to a lead that needs
// nothing.
func TestTheAppNamesTheLeadThatKeepsAgentsQueued(t *testing.T) {
	t.Parallel()
	agents := func(lead contract.State) []api.Agent {
		return []api.Agent{
			{Name: "lead", Kind: declaredKind, ReportsTo: "operator", State: string(lead)},
			{Name: "builder", Kind: declaredKind, ReportsTo: "lead", State: string(contract.Queued)},
			{Name: "tester", Kind: declaredKind, ReportsTo: "lead", State: string(contract.Queued)},
		}
	}
	guard := []api.NeedsYou{{Project: "acme", Agent: "tester", Kind: string(contract.NeedGuard)}}
	for name, c := range map[string]struct {
		lead  contract.State
		hold  map[string]plan.Stop
		needs []api.NeedsYou
		want  []tui.LeadOff
	}{
		"paused by a person":         {contract.NotStarted, map[string]plan.Stop{"lead": {By: "park", Reason: plan.Parked}}, nil, []tui.LeadOff{{Lead: "lead", How: "paused", N: 2}}},
		"stopped by a person":        {contract.Held, map[string]plan.Stop{"lead": {By: "stop"}}, nil, []tui.LeadOff{{Lead: "lead", How: "stopped", N: 2}}},
		"stood down with the fleet":  {contract.Held, map[string]plan.Stop{"lead": {By: "stop --all", For: plan.StoodDownBy}}, nil, []tui.LeadOff{{Lead: "lead", How: "stopped", N: 2}}},
		"one held by a guard":        {contract.Held, map[string]plan.Stop{"lead": {By: "stop"}}, guard, []tui.LeadOff{{Lead: "lead", How: "stopped", N: 1}}},
		"paused by a round for room": {contract.NotStarted, map[string]plan.Stop{"lead": {By: plan.BySkein, Reason: plan.Parked, For: "made room: x"}}, nil, nil},
		"asleep":                     {contract.NotStarted, map[string]plan.Stop{"lead": {By: plan.BySkein, Reason: plan.Asleep, For: plan.IdleTimeout}}, nil, nil},
		"paused by an Engine stop":   {contract.NotStarted, map[string]plan.Stop{"lead": {By: "engine stop", Reason: plan.Parked, For: plan.EngineStop}}, nil, nil},
		"not held":                   {contract.NotStarted, nil, nil, nil},
		"running":                    {contract.Idle, map[string]plan.Stop{"lead": {By: "park", Reason: plan.Parked}}, nil, nil},
	} {
		if got := leadsOff(agents(c.lead), c.hold, c.needs, "acme"); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, not %+v", name, got, c.want)
		}
	}
}

// After a stop of the Engine that paused its agents first, one start of the
// fleet starts those, one on demand among them, and lets their holds go. An
// agent paused for anything else stays, and a dry run says so and writes
// nothing.
//
// What it costs when this fails: a person who stopped the Engine for a moment
// starts every agent again by name, or the start runs one a lead put away.
func TestAFleetStartBringsBackWhatAnEngineStopPaused(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	const onDemand = "start    = \"on-demand\"\n"
	const second = "\n[[agent]]\nname = \"tester\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"tester\"\n"
	for name, roster := range map[string]string{"declared": parkRoster + second, "on demand": parkRoster + onDemand + second} { //nolint:paralleltest // serial, as the test
		t.Run(name, func(t *testing.T) {
			p, _ := enginedOver(t, roster, nil)
			p.worktree(t, "tester")
			holds := holdsOf(envDirs(t), "acme")
			for a, whom := range map[string]string{"builder": plan.EngineStop, "tester": ""} {
				if err := holds.HoldParked(t.Context(), a, "operator", whom, fleetNow()); err != nil {
					t.Fatal(err)
				}
			}
			up := func() (string, int) {
				return capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
			}
			con.SetDryRun(true)
			out, _ := up()
			if h, err := holds.ReadStopped(); err != nil || h["builder"].For != plan.EngineStop || len(p.starts()) != 0 {
				t.Fatalf("the dry run left %+v, %v, and started %v:\n%s", h, err, p.starts(), out)
			}
			con.SetDryRun(false)
			out, code := up()
			if code != 0 || len(p.starts()) != 1 || !strings.Contains(out, "started 1; 1 agent is paused; skein agent start NAME starts one") {
				t.Errorf("exit %d, starts %v:\n%s", code, p.starts(), out)
			}
			h, err := holds.ReadStopped()
			if _, held := h["builder"]; err != nil || held || h["tester"].Reason != plan.Parked {
				t.Errorf("after the start the holds are %+v, %v, want tester's alone", h, err)
			}
		})
	}
}
