package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	goui "github.com/birdtable/go-console/ui"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/domain/guard"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// typedFrame is line as a person types it and what do prints for it at a
// terminal 80 columns wide, where a long line goes on under its own column,
// with the run's reason line under it, held to the page's frame id.
func typedFrame(t *testing.T, id, line string, do func() int) {
	t.Helper()
	useConsole(t, NewConsole(goui.On(goui.Terminal{Width: 80, Height: 24})))
	dryRun(t, false)
	ui.Fresh()
	t.Cleanup(ui.Fresh)
	out, _ := capture(t, do)
	reason := ui.Cause.Load() // as root's runToken picks it
	if e := ui.Ended.Load(); e != nil && e.Reason() != "" {
		reason = e.Reason()
	}
	if reason != "" {
		out += "\n" + words.ReasonLineOf(reason) + "\n"
	}
	got := "$ " + line + "\n" + out
	pageframe.Same(t, id, got)
	uitest.Golden(t, "frame-"+id+"-80", got)
}

// pageCounts has the Engine keep a reading of project with agents, and answers
// with now, the time it was taken.
func pageCounts(t *testing.T, project string, agents []AgentStatus) {
	t.Helper()
	report, err := json.Marshal(StatusReport{Schema: 1, Project: project, Agents: agents}) //nolint:forbidigo // the reading the Engine keeps, as its worker writes it
	if err != nil {
		t.Fatal(err)
	}
	swap(t, &EngineReadings, func(string) ReadingRows {
		return countReading{got: spec.EngineReading{At: fleetNow().Add(-time.Second), Report: report}}
	})
}

// pageAgents is n agents in state, the first of them named.
func pageAgents(n int, state contract.State, named ...string) []AgentStatus {
	out := make([]AgentStatus, n)
	for i := range out {
		out[i] = AgentStatus{Name: fmt.Sprintf("%s-%d", strings.ReplaceAll(string(state), " ", "-"), i), State: string(state)}
		if i < len(named) {
			out[i].Name = named[i]
		}
	}
	return out
}

// pageFleet is the page's fleet, 28 agents with 6 at work, hub for 12 minutes.
func pageFleet() []AgentStatus {
	up := pageAgents(6, contract.Working, "hub")
	up[0].Engine = &EngineAgent{State: string(contract.Working), Since: fleetNow().Add(-12*time.Minute - time.Second)}
	return append(append(append(up, pageAgents(10, contract.Queued)...), pageAgents(11, contract.Exited)...), pageAgents(1, contract.StoppedUnexpectedly)...)
}

// The page's typed frames, each as its command prints it: a fleet at rest, a
// fleet start with some queued and with a failure, a start at the fleet's
// share, one of an agent that runs, and a stop refused over unsaved work.
//
// What it costs when this fails: a typed answer says what happened in other
// words than the page a person agreed to.
func TestTheTypedAnswersAreThePages(t *testing.T) { //nolint:paralleltest // serial: captured output, and it swaps the clock and the Engine's readings
	now := time.Now()
	swap(t, &fleetNow, func() time.Time { return now })
	p := newProject(t, strings.Replace(asleepRoster, "cap = 2", "cap = 6", 1))
	ask := RosterAsk{File: p.file}
	count := func(starts string) {
		ask.Starts = starts
		AnswerFirst(t.Context(), envDirs(t), ask, p.file)
	}

	t.Run("a fleet at rest", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		shop := newProject(t, strings.Replace(asleepRoster, `project = "acme"`, `project = "shop"`, 1))
		var rests []AgentStatus
		for i, a := range pageAgents(30, contract.Exited) {
			a.Team = fmt.Sprintf("team-%d", i%4)
			rests = append(rests, a)
		}
		pageCounts(t, "shop", rests)
		here := filepath.Join(isolate.TempDir(t), "skein.toml")
		if err := os.WriteFile(here, []byte(asleepRoster), 0o600); err != nil {
			t.Fatal(err)
		}
		was, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		typedFrame(t, "5.3", "skein fleet show shop", func() int {
			t.Chdir(filepath.Dir(here))
			AnswerFirst(t.Context(), envDirs(t), RosterAsk{File: "skein.toml", Project: "shop"}, shop.file)
			t.Chdir(was) // where its golden is
			code := sayStatus(envDirs(t), StatusReport{Project: "shop", Agents: rests}, StatusOptions{Fleet: true}, nil, true)
			con.Log("\n$ skein --fleet shop\nopens the app on shop's screen") // the page's own words: the app's frames hold its screen
			return code
		})
	})

	swap(t, &loginServiceHere, true) // the unit is the fake's, whatever system this is
	swap(t, &launchd, func() spec.Service { return &fakeEngineUnit{} })
	done := func(verb, name string) spec.EngineAction { return did(verb, name, spec.EngineActionDone, "") }
	t.Run("a fleet start", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		typedFrame(t, "8.1", "skein fleet start", func() int {
			ask.Counts = true
			count("")
			return startPlays(t, played{13, true}, 0, heldEnding(3, 10), []string{"the disk is nearly full", "memory is low"}, done("resumed", "hub"), done("started", "steward"), done("started", "e2e"))
		})
	})
	t.Run("a fleet start whose lead fails", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		typedFrame(t, "8.2", "skein fleet start", func() int {
			count("")
			return startPlays(t, played{13, true}, ending.Code(ending.Failed), applyFailed(1, 0, 0, []string{"hub"}), nil,
				did("queued", "e2e", spec.EngineActionRefused, "hub is not up"), did("failed", "hub", spec.EngineActionFailed, "start: skein waited 30 s for the Engine"), done("started", "steward"))
		})
	})

	ask.Counts = false
	t.Run("a start at the share", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		pageCounts(t, "acme", append(pageFleet(), AgentStatus{Name: "api-lead", State: string(contract.Exited)}))
		idle := func(d time.Duration) plan.Observed {
			return plan.Observed{Held: true, State: contract.Idle, IdleSince: now.Add(-d)}
		}
		fl := &crew{}
		fl.Dirs, fl.Now = envDirs(t), func() time.Time { return now }
		fl.Roster = &formation.Formation{Project: "acme"}
		fl.Agents = []plan.Agent{{Name: "hub"}, {Name: "api-lead", Parent: "hub"}, {Name: "steward", Parent: "hub"}, {Name: "e2e", Parent: "hub"}}
		fl.World.Observed = map[string]plan.Observed{"e2e": idle(40 * time.Minute), "steward": idle(2 * time.Hour)}
		full := guardcontract.Verdict{Guard: guard.NameCap, Refused: true}.At(6, 6)
		typedFrame(t, "8.3", "skein agent start api-lead", func() int {
			count("api-lead")
			return queuedStart(t.Context(), fl, plan.Action{Do: plan.Queued, Agent: "api-lead", Guard: guard.NameCap, Reason: "cap 6 reached", Verdicts: []guardcontract.Verdict{full}}, "")
		})
	})
	t.Run("a start of one that runs", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		pageCounts(t, "acme", pageFleet())
		p.fake.Hold("acme", "hub")
		p.session(t, map[string]string{"hub": "busy"})
		typedFrame(t, "8.4", "skein agent start hub", func() int {
			count("hub")
			return Start(StartOptions{File: p.file, Name: "hub"})
		})
	})
	t.Run("a stop that would lose work", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		pageCounts(t, "acme", pageFleet())
		typedFrame(t, "8.6", "skein agent stop web-builder", func() int {
			count("")
			return endUnsaved("web-builder", stopOutcome{Unsaved: true, Why: "2 commits aren't pushed, and 1 file is changed"})
		})
	})
}

// The page's 8.5, the agents as a script reads them. The page draws a count
// line over rows in columns; what is printed stays one line an agent, a tab
// between its cells, because scripts read this output, so the page's file says
// that. The page's second half, bare skein in a pipe, is left out of the file:
// it prints its help, which frame 8.0 holds.
//
// What it costs when this fails: a script that cuts the lines at their tabs
// reads the wrong cell, and nothing told its author.
func TestThePlainAgentsAreThePages(t *testing.T) { //nolint:paralleltest // serial: captured output, and it swaps the clock
	now := time.Date(2026, 12, 10, 12, 30, 0, 0, time.Local)
	swap(t, &fleetNow, func() time.Time { return now })
	used := func(tokens int) *int { return &tokens }
	r := StatusReport{Project: "acme", Agents: []AgentStatus{
		{Name: "hub", Role: "hub", ReportsTo: "operator", State: string(contract.WaitingOnYou), Needs: string(contract.NeedQuestion)},
		{Name: "web-lead", Role: "lead", ReportsTo: "hub", State: string(contract.Working), Context: used(123_000), agentRun: agentRun{ContextLimit: 300_000}},
		{Name: "web-builder", Role: "builder", ReportsTo: "web-lead", State: string(contract.Working), Needs: string(contract.NeedStalled)},
		{Name: "ops-lead", Role: "lead", ReportsTo: "hub", State: string(contract.Idle), Context: used(36_000), agentRun: agentRun{ContextLimit: 300_000}},
		{Name: "ops-designer", Role: "designer", ReportsTo: "ops-lead", State: string(contract.Working), Context: used(189_000), agentRun: agentRun{ContextLimit: 300_000}},
		{
			Name: "api-lead", Role: "lead", ReportsTo: "hub", State: string(contract.Exited),
			Engine: &EngineAgent{State: spec.AgentStopped, Since: time.Date(2026, 12, 10, 9, 40, 0, 0, time.Local)},
		},
		{
			Name: "api-fixer-2", Role: "fixer", ReportsTo: "hub", State: string(contract.StoppedUnexpectedly),
			Engine: &EngineAgent{State: spec.AgentStopped, Since: time.Date(2026, 12, 10, 10, 2, 0, 0, time.Local)},
		},
	}}
	typedFrame(t, "8.5", "skein agent --plain | cat", func() int {
		return sayStatus(envDirs(t), r, StatusOptions{Tree: true, Plain: true}, nil, true)
	})
}
