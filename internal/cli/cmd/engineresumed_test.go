package cmd

import (
	"context"
	"os"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// A fleet is one count, and by name only the agents that did not come back:
// after a restart those that ran before it and do not now, and after a start,
// where nothing says what ran before, those that fell. One that can't be read
// is counted as unread, never as gone nor as none (R5); --json names every
// agent.
//
// What it costs when this fails: fifty names hide the one agent that is gone,
// or a script that reads --json loses them.
func TestAFleetIsOneCountAndNamesWhoDidNotComeBack(t *testing.T) { //nolint:paralleltest // serial: ui.Run is the run's
	p := newProject(t, asleepRoster)
	const run, fell, off, unread = contract.Idle, contract.StoppedUnexpectedly, contract.NotStarted, contract.Unknown
	for _, c := range []struct {
		name   string
		states []contract.State // of a, b, c and d
		before []string
		read   bool // what ran before was read
		code   int
		plan   string
		says   string
		json   string
	}{
		{
			name: "all back", states: []contract.State{run, contract.Working, off}, before: []string{"a", "b"}, read: true,
			plan: "acme: 2 agents run", says: "acme: 2 agents resumed", json: "acme: 2 agents resumed: a, b; not running: c",
		},
		{
			name: "one gone, one that had fallen before", states: []contract.State{run, contract.Exited, fell}, before: []string{"a", "b"}, read: true,
			plan: "acme: 1 agent runs", says: "acme: 1 agent resumed; did not come back: b", json: "acme: 1 agent resumed: a; did not come back: b; not running: c",
		},
		{
			name: "after a start", states: []contract.State{run, fell, off, contract.Held},
			plan: "acme: 1 agent runs", says: "acme: 1 agent resumed; did not come back: b", json: "acme: 1 agent resumed: a; did not come back: b; not running: c, d",
		},
		{
			name: "one unread", states: []contract.State{unread, off}, before: []string{"a"}, read: true,
			plan: "acme: 1 agent unread", says: "acme: 1 agent unread", json: "acme: 1 agent unread: a; not running: b",
		},
		{name: "none", states: []contract.State{off}, read: true, plan: "acme: no agent runs", says: "acme: no agent runs", json: "acme: no agent runs; not running: a"},
		{
			name: "not read", before: []string{"a"}, read: true, code: ending.Code(ending.Failed),
			plan: "acme: its agents are unread: what runs there could not be read",
			says: "acme: its agents are unread: what runs there could not be read", json: "acme: its agents are unread: what runs there could not be read",
		},
	} {
		var st StatusReport
		for i, s := range c.states {
			st.Agents = append(st.Agents, AgentStatus{Name: string(rune('a' + i)), State: string(s)})
		}
		r := fleetRunsOf(t.Context(), envDirs(t), "acme", p.file, func(context.Context, paths.Dirs, string) (StatusReport, int) { return st, c.code })
		before := ranBefore{}
		if c.read {
			before["acme"] = c.before
		}
		swap(t, &ui.Run.JSON, false)
		if got := r.plan(); got != c.plan {
			t.Errorf("%s: the plan is %q, want %q", c.name, got, c.plan)
		}
		if got := r.resumed(before); got != c.says {
			t.Errorf("%s: %q, want %q", c.name, got, c.says)
		}
		swap(t, &ui.Run.JSON, true)
		if got := r.resumed(before); got != c.json {
			t.Errorf("%s: under --json %q, want %q", c.name, got, c.json)
		}
	}
}

// engine restart counts each fleet once, after the new Engine is up, and
// names the agent whose session ended while the Engine was away.
//
// What it costs when this fails: a person reads each fleet's agents twice, or
// a restart that lost an agent reads as one that lost none.
func TestARestartCountsEachFleetOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name string
		ends bool // builder's session ends with the old Engine
		want string
	}{
		{name: "it comes back", want: "acme: 1 agent resumed"},
		{name: "it does not", ends: true, want: "acme: no agent runs; did not come back: builder"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			p.fake.Hold("acme", "builder")
			p.session(t, map[string]string{"builder": "idle"})
			unitHere(t)
			d := envDirs(t)
			if err := os.MkdirAll(d.State, 0o700); err != nil { // the Engine that ran made it
				t.Fatal(err)
			}
			list := &memoryFleets{have: []spec.Fleet{{Name: "acme", File: p.file}}}
			swap(t, &Engine.List, func(string) spec.FleetList { return list })
			door := stopDoor(spec.EngineFleet{Name: "acme", File: p.file})
			stop := door.applied
			door.applied = func(m spec.EngineCommand) (spec.EngineApplied, bool) {
				if c.ends {
					p.fake = fakelauncher.New()
					p.gone(t)
				}
				return stop(m)
			}
			engineHere(t, door, &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}})
			dryRun(t, false)
			out, code := capture(t, func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) })
			if code != 0 || strings.Count(out, "acme") != 1 || !strings.Contains(out, c.want+"\n") {
				t.Errorf("exit %d, want %q and no other line of acme:\n%s", code, c.want, out)
			}
			says(t, "the end", out, "the Engine is up: 1 fleet resumed")
		})
	}
}
