package cmd

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// wakeJobs is the job history of an Engine down until its unit is started.
type wakeJobs struct {
	spec.JobHistory
	unit *fakeEngineUnit
}

func (w wakeJobs) JobRuns(context.Context, spec.JobRunsAsk) ([]spec.JobRun, error) {
	return nil, downUntil(w.unit)
}

// A read of the past, typed by a person while the Engine is down, starts it
// and says so in one line, which --json leaves out; an agent's starts
// nothing, says the past is unread and ends not ready; and with the Engine
// up neither says a word of it.
//
// What it costs when this fails: a person asking what happened last night is
// sent to a second command, a script's JSON holds a line that is not JSON,
// or an agent starts the Engine, which only a person does.
func TestAReadOfThePastStartsTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and EngineJobHistory
	p := newProject(t, asleepRoster)
	roster := strings.Replace(asleepRoster, "skein = \"0.1\"\n", "skein = \"0.1\"\nhome = \""+filepath.ToSlash(p.home)+"\"\n", 1)
	if err := os.WriteFile(p.file, []byte(roster), 0o600); err != nil { // a Windows path's backslashes are escapes in TOML
		t.Fatal(err)
	}
	d := paths.Dirs{Home: p.home, State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	swap(t, &launchdHere, true)
	for _, c := range []struct {
		name, reads string
		run         func(asJSON bool) int
	}{
		{"job history", "to read the history", func(j bool) int { return JobHistory(t.Context(), d, JobHistoryOptions{JSON: j}) }},
		{"usage", "to read usage", func(j bool) int { return Usage(t.Context(), d, UsageOptions{File: p.file, JSON: j}) }},
		{"report", "to read the report", func(j bool) int { return MorningReport(d, ReportOptions{File: p.file, JSON: j}) }},
	} {
		said := regexp.MustCompile(`(?m)^Engine started ` + c.reads + ` \(\d+\.\d s\)$`)
		for _, k := range []struct {
			who            string
			agent          string
			up, json, line bool
			starts         int
		}{
			{who: "person", starts: 1, line: true},
			{who: "person's --json", json: true, starts: 1},
			{who: "agent", agent: "hub"},
			{who: "person, the Engine up", up: true},
		} {
			t.Run(c.name+" by "+k.who, func(t *testing.T) { //nolint:paralleltest // serial: as its test
				unit, door := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}, &fakeDoor{}
				if k.up {
					door.upAt = 1
				}
				engineHere(t, door, unit)
				swap(t, &EngineJobHistory, func(string) spec.JobHistory { return wakeJobs{unit: unit} })
				if k.up {
					unit.starts = 1 // the history's fake answers
				}
				was := unit.starts
				t.Setenv("SKEIN_AGENT", k.agent)
				dryRun(t, true) // as the root leaves a command with no --apply
				out, code := capture(t, func() int { return c.run(k.json) })
				if got := unit.starts - was; got != k.starts {
					t.Errorf("%d starts, want %d:\n%s", got, k.starts, out)
				}
				if got := said.MatchString(out); got != k.line || !k.line && strings.Contains(out, "Engine started") {
					t.Errorf("says the start %v, want %v:\n%s", got, k.line, out)
				}
				if k.agent != "" && (code != ending.Code(ending.NotReady) || !strings.Contains(out, "unread: the Engine isn't running; a person's command starts it")) {
					t.Errorf("an agent's: exit %d, want 4 and unread:\n%s", code, out)
				}
				if strings.Contains(out, "dev.skein.engine") {
					t.Errorf("more than one line of the start:\n%s", out)
				}
			})
		}
	}
}

// An acting command that starts the Engine says how long it took.
//
// What it costs when this fails: a person waits out a start with no word of
// what the wait was.
func TestAnActingCommandSaysTheEngineStarted(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and launchd
	swap(t, &launchdHere, true)
	unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	engineHere(t, &fakeDoor{}, unit)
	dryRun(t, false)
	out, _ := capture(t, func() int {
		_, _, down := wakeEngine(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme", ownRound)
		if down != nil {
			t.Error(down)
		}
		return 0
	})
	if !regexp.MustCompile(`(?m)^\s*Engine started \(\d+\.\d s\)$`).MatchString(out) || unit.starts != 1 {
		t.Errorf("%d starts, said:\n%s", unit.starts, out)
	}
}

// Status with the Engine down says nothing of it while no agent runs and no
// start waits, and names it unread while one does. What else is unread is
// said either way.
//
// What it costs when this fails: every morning's status warns of an Engine
// nothing needs, or a live agent's status hides that its Engine is gone.
func TestStatusSaysNothingOfAnEngineNothingNeeds(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	engineHere(t, &fakeDoor{}, &fakeEngineUnit{})
	gone, other := "the agents' contexts: "+spec.ErrEngineDown.Error(), "machine.toml: no such key"
	for state, needs := range map[contract.State]bool{
		contract.Idle: true, contract.Working: true, contract.Queued: true, contract.Unknown: true, contract.StoppedUnexpectedly: true,
		contract.NotStarted: false, contract.Exited: false,
	} {
		r := StatusReport{Agents: []AgentStatus{{Name: "hub", State: string(state)}}, Unread: []string{gone, other}}
		if got := r.needsEngine(); got != needs {
			t.Errorf("%s: needs the Engine %v, want %v", state, got, needs)
		}
		r.quietEngine()
		if got := strings.Join(r.Unread, "\n"); strings.Contains(got, gone) != needs || !strings.Contains(got, other) {
			t.Errorf("%s: unread %q", state, got)
		}
	}
}

// With the Engine down, an agent whose session list was read and holds
// nothing of it reads exited or not started by its own transcripts; one
// that may run, or whose transcripts can't be read, stays unknown.
//
// What it costs when this fails: a resting fleet reads unknown, agent by
// agent, whenever the Engine is stopped, or a session that may run is
// called exited.
func TestStatusSettlesARestingAgentWithNoEngine(t *testing.T) {
	t.Parallel()
	down := "its binding could not be read: " + spec.ErrEngineDown.Error()
	for _, c := range []struct {
		name      string
		why       string
		noSession bool
		noList    string
		ran       spec.Tri
		want      contract.State
	}{
		{"it ran before", down, true, "", spec.Yes, contract.Exited},
		{"it never ran", down, true, "", spec.No, contract.NotStarted},
		{"its transcripts are unread", down, true, "", spec.Unread, contract.Unknown},
		{"a session may be its own", down, false, "", spec.Yes, contract.Unknown},
		{"the list is unread", down, true, "claude's session list is unread", spec.Yes, contract.Unknown},
		{"another fault", "its binding could not be read: no such table", true, "", spec.Yes, contract.Unknown},
	} {
		r := StatusReport{NoList: c.noList, Agents: []AgentStatus{{Name: "hub", State: string(contract.Unknown), Why: c.why, noSession: c.noSession}}}
		r.settleEngineless(func(string) spec.Tri { return c.ran })
		if got := r.Agents[0]; got.State != string(c.want) || (got.Why == "") != (c.want != contract.Unknown) {
			t.Errorf("%s: %s, why %q, want %s", c.name, got.State, got.Why, c.want)
		}
	}
}
