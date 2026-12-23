package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fleet list says what needs a person first, the longest wait first, then
// each fleet by its count line; a fleet whose counts were not read says so,
// never 0.
//
// What it costs when this fails: a person with six fleets has to open each to
// find the agent that waits on them.
func TestGoldenFleetList(t *testing.T) { //nolint:paralleltest // serial: it swaps the fleets' reading and the clock
	now := time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC)
	swap(t, &fleetNow, func() time.Time { return now })
	long, short := now.Add(-95*time.Minute), now.Add(-12*time.Minute)
	read := []tui.Fleet{
		{Name: "acme", Read: true, Running: 6, NeedsYou: 2, Queued: 10, Off: 11, Down: 1},
		{Name: "ops", Why: "its agents' records did not open"},
		{Name: "shop", Read: true, Queued: 2, Keeps: tui.KeepsStopped, Ends: 5},
	}
	out, _ := capture(t, func() int {
		sayFleets([]projectscope.Project{
			{Name: "acme", File: "/code/acme/skein.toml", Status: projectscope.OK},
			{Name: "gone", File: "/code/gone/skein.toml", Status: projectscope.Missing},
			{Name: "ops", File: "/code/ops/skein.toml", Status: projectscope.OK},
			{Name: "shop", File: "/code/shop/skein.toml", Status: projectscope.OK},
		}, tui.World{Fleets: read, Needs: []tui.Need{
			{Fleet: "acme", Agent: "hub", Reason: "waiting on an answer: answer in its session", Since: &long},
			{Fleet: "acme", Agent: "builder-2", Reason: "waiting on a permission prompt: answer in its session", Since: &short},
			{Fleet: "this computer", Agent: "tests", Reason: "holds a slot of tests and does nothing: nudge it or look"},
		}})
		return 0
	})
	golden(t, "screen-fleet-list.txt", out)
}

// skein engine opens on since when the Engine is up and how it was started,
// then what it does for itself, by fleet.
//
// What it costs when this fails: a person scrolls past every setting to learn
// whether the Engine is up.
func TestGoldenEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineLooks and the clock
	now := time.Date(2026, 12, 10, 13, 5, 0, 0, time.Local)
	swap(t, &engineLookClock, func() time.Time { return now })
	busy, none, some, waited, took := now.Add(-3*time.Minute), 0, 3, 4*time.Second, 2*time.Second
	swap(t, &EngineLooks, func(string) spec.EngineLook {
		return engineLooks{run: spec.EngineOwnRun{StartedAt: now.Add(-time.Hour), NeededBy: "acme's hub runs"}, jobs: []spec.JobState{
			{Name: "writer", Waiting: &none}, {Name: "intake", Waiting: &none},
			{Name: "writer acme", BusySince: &busy, BusyWith: "3 writes in one transaction", Waiting: &some, LongestWait: &waited}, {Name: "intake acme", Waiting: &none},
			{Name: "compaction acme", LastAt: &busy, LastUnit: &took},
		}}
	})
	out, _ := capture(t, func() int { return EngineLookRun(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, false) })
	head, _, ok := strings.Cut(out, "Fleets\n")
	if !ok {
		t.Fatalf("no fleets under the Engine's jobs:\n%s", out)
	}
	golden(t, "screen-engine.txt", head)
}

// A start's ending counts what came of every agent: what started and what
// waits, with the line that starts the rest, or what failed, with the line
// that tries it again.
//
// What it costs when this fails: a person reads "stopped" of a fleet that did
// all it could, or has to work out what to type after a failure.
func TestGoldenStartEndings(t *testing.T) { //nolint:paralleltest // serial: it captures stdout
	var out strings.Builder
	for _, e := range []ui.Ending{heldEnding(3, 10), applyFailed(1, 0, 0, []string{"hub"}), applyFailed(2, 10, 0, []string{"hub", "e2e"})} {
		said, _ := capture(t, func() int { return ui.End(e) })
		out.WriteString(said)
	}
	golden(t, "screen-start-endings.txt", out.String())
}

// A refused engine stop lists each agent that runs, where skein can't close
// one or can't read it, and what to do.
//
// What it costs when this fails: a person stops the Engine under agents they
// did not know ran.
func TestGoldenEngineStopRefused(t *testing.T) { //nolint:paralleltest // serial: it captures stdout
	out, _ := capture(t, func() int {
		return refuseRunning([]busyFleet{{name: "acme", held: []string{"hub", "builder"}, outside: []string{"scout"}}, {name: "shop", unread: []string{"api-lead"}}}, nil)
	})
	golden(t, "screen-engine-stop-refused.txt", out)
}

// doctor says each topic in one line, an agent or a workspace past the third
// counted, and what is the same of many said once.
//
// What it costs when this fails: a fleet of 28 agents prints 118 lines, and
// the one that says what is missing is lost among them.
func TestGoldenDoctor(t *testing.T) { //nolint:paralleltest // serial: it captures stdout
	var r DoctorReport
	r.Claude.Version, r.Claude.Tested = "2.1.340", true
	r.Homes = []DoctorHome{
		{Label: "default", Source: "~/.claude", Account: "work", Agents: []string{"hub", "builder-1", "builder-2", "reviewer"}, Settings: []spec.Setting{{Key: "autoContinueAtUsageLimit", Value: "on"}, {Key: "crossSessionInbound", Value: "ask", Default: true}}},
		{Label: "spare", Source: "machine.toml", Unread: "it is not there", Agents: []string{"e2e"}},
	}
	r.Cswap = DoctorCswap{Present: true, Accounts: []string{"work", "spare"}, Active: "work", Windows: []string{"work: session 41%, week 10%", "spare: week 96%"}}
	r.Machine, r.Plugin.Installed, r.Plugin.From, r.Plugin.HTTPHook = "read", "v0.6.0", "/usr/local/bin/skein", "off"
	r.Jobs = []string{"tests catches go test", "build catches go build"}
	r.Access.Repos = 1
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	r.Contract = []DoctorContract{
		{Agent: "hub", Brief: "1", Binary: "2", At: at, Fix: "skein agent start hub --fresh"},
		{Agent: "e2e", Brief: "1", Binary: "2", At: at.Add(time.Hour), Fix: "skein agent start hub --fresh"},
	}
	r.Layouts = []DoctorLayout{{Launcher: "superset", Layout: "clone", Agents: []string{"hub"}, Cost: "about 2 to 3 git launches a minute idle"}}
	r.Orphans = []DoctorOrphan{{Launcher: "superset", Agent: "old-1", Workspace: "acme-old-1"}, {Launcher: "superset", Agent: "old-2", Workspace: "acme-old-2"}}
	r.Disk = []string{"212 GiB free"}
	r.Guard.Account, r.Guard.Verdict = "on", "work has room"
	for _, a := range []string{"hub", "builder-1", "builder-2", "reviewer"} {
		r.Warnings = append(r.Warnings, a+" runs in bypassPermissions: deny rules and skein's guards still hold")
	}
	r.Unread = []string{"the list of fleets: no answer"}
	out, _ := capture(t, func() int { printDoctor(r); return 0 })
	golden(t, "screen-doctor.txt", out)
}
