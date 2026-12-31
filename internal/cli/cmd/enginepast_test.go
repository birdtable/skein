package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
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
// up neither says a word of it. Under --dry-run a person's starts nothing
// too and says why, under --quiet as well, which leaves out the start's line
// alone.
//
// What it costs when this fails: a person asking what happened last night is
// sent to a second command, a script's JSON holds a line that is not JSON,
// an agent starts the Engine, which only a person does, or --dry-run does.
func TestAReadOfThePastStartsTheEngine(t *testing.T) { // serial: it swaps EngineDoor, launchd and EngineJobHistory
	p := newProject(t, asleepRoster)
	roster := strings.Replace(asleepRoster, "skein = \"0.1\"\n", "skein = \"0.1\"\nhome = \""+filepath.ToSlash(p.home)+"\"\n", 1)
	if err := os.WriteFile(p.file, []byte(roster), 0o600); err != nil { // a Windows path's backslashes are escapes in TOML
		t.Fatal(err)
	}
	d := paths.Dirs{Home: p.home, State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	swap(t, &loginServiceHere, true)
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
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
			dry, quiet     bool
			starts         int
		}{
			{who: "person", starts: 1, line: true},
			{who: "person's --json", json: true, starts: 1},
			{who: "agent", agent: "hub"},
			{who: "person, the Engine up", up: true},
			{who: "person's --dry-run", dry: true},
			{who: "person's --dry-run --json", dry: true, json: true},
			{who: "person's --dry-run --quiet", dry: true, quiet: true},
			{who: "person's --quiet", quiet: true, starts: 1},
		} {
			t.Run(c.name+" by "+k.who, func(t *testing.T) { // serial: as its test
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
				dryRun(t, true) // as the root leaves a command with no
				ui.Run.DryRun, ui.Run.Quiet = k.dry, k.quiet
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
				if k.dry && (code != ending.Code(ending.NotReady) || !strings.Contains(out, pastDry)) {
					t.Errorf("a dry run's: exit %d, want 4 and %q:\n%s", code, pastDry, out)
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
	swap(t, &loginServiceHere, true)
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
	// Unknown for how its last session ended alone, it runs nothing; where
	// the Engine being down is what kept that unread, it may have fallen.
	for ledgerDown, needs := range map[bool]bool{false: false, true: true} {
		r := StatusReport{Agents: []AgentStatus{{Name: "hub", State: string(contract.Unknown), gone: true, ledgerDown: ledgerDown}}, Unread: []string{gone, other}}
		if got, rests := r.needsEngine(), r.quietEngine(); got != needs || rests == needs {
			t.Errorf("its process gone, the ledger unread for the Engine %v: needs the Engine %v, rests %v, want needs %v", ledgerDown, got, rests, needs)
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

// Usage and the report of a person whose Engine can't be started still
// print, exit 0, and say on stderr why the Engine's part is unread and how to
// start it, --json too; the job history, which is nothing without the
// Engine, is not ready.
//
// What it costs when this fails: a broken Engine takes the whole morning
// report with it, or the report's gaps are never said.
func TestAReadGoesOnWhereTheEngineCantBeStarted(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and EngineJobHistory
	p := newProject(t, asleepRoster)
	roster := strings.Replace(asleepRoster, "skein = \"0.1\"\n", "skein = \"0.1\"\nhome = \""+filepath.ToSlash(p.home)+"\"\n", 1)
	if err := os.WriteFile(p.file, []byte(roster), 0o600); err != nil { // a Windows path's backslashes are escapes in TOML
		t.Fatal(err)
	}
	d := paths.Dirs{Home: p.home, State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	swap(t, &loginServiceHere, true)
	engineHere(t, &fakeDoor{}, &fakeEngineUnit{stateErr: errors.New("no session")})
	swap(t, &EngineJobHistory, func(string) spec.JobHistory { return wakeJobs{unit: &fakeEngineUnit{}} })
	for _, c := range []struct {
		name string
		code int
		run  func() int
	}{
		{"usage", 0, func() int { return Usage(t.Context(), d, UsageOptions{File: p.file}) }},
		{"usage --json", 0, func() int { return Usage(t.Context(), d, UsageOptions{File: p.file, JSON: true}) }},
		{"report", 0, func() int { return MorningReport(d, ReportOptions{File: p.file}) }},
		{"report --json", 0, func() int { return MorningReport(d, ReportOptions{File: p.file, JSON: true}) }},
		{"job history", ending.Code(ending.NotReady), func() int { return JobHistory(t.Context(), d, JobHistoryOptions{}) }},
	} {
		out, code := capture(t, c.run)
		if code != c.code || !strings.Contains(out, "could not be started") || !strings.Contains(out, "Start it: skein engine start") {
			t.Errorf("%s: exit %d, want %d and why the Engine did not start:\n%s", c.name, code, c.code, out)
		}
		if c.code == 0 && !strings.Contains(out, "unread: ") {
			t.Errorf("%s does not say its part is unread:\n%s", c.name, out)
		}
	}
}

// Where no Engine has run, the bindings read as none and the ledger alone is
// unread for it: such an agent is settled too, with no context to read and no
// word of its held notes; its own other notes stay, and a ledger unread for
// another fault settles nothing.
//
// What it costs when this fails: status on a new machine calls every agent
// unknown and warns of an Engine nothing needs.
func TestStatusSettlesAnAgentWhereNoEngineHasRun(t *testing.T) {
	t.Parallel()
	const why = "no live session record, and its transcript was not read"
	held := "held: held notes unread: " + spec.ErrEngineNeverRan.Error()
	r := StatusReport{Unread: []string{"the agents' contexts: " + spec.ErrEngineNeverRan.Error()},
		Agents: []AgentStatus{{Name: "hub", State: string(contract.Unknown), Why: why, noSession: true, ledgerDown: true, ContextLimit: 1000, Note: "adopted; " + held}}}
	r.settleEngineless(func(string) spec.Tri { return spec.No })
	resting := r.quietEngine()
	a := r.Agents[0]
	if a.State != string(contract.NotStarted) || a.Why != "" || a.Note != "adopted" || a.contextText() != "no context" || !resting || len(r.Unread) != 0 {
		t.Errorf("%s, why %q, note %q, %q, resting %v, unread %q", a.State, a.Why, a.Note, a.contextText(), resting, r.Unread)
	}
	for ledgerDown, want := range map[bool]string{true: "no context", false: "context unread of 1,000"} { // the gathering read its folder whole and found it never ran
		r = StatusReport{Agents: []AgentStatus{{Name: "hub", State: string(contract.NotStarted), noSession: true, ledgerDown: ledgerDown, ContextLimit: 1000}}}
		r.settleEngineless(func(string) spec.Tri { return spec.Unread })
		if a := r.Agents[0]; a.State != string(contract.NotStarted) || a.contextText() != want {
			t.Errorf("found not started, the ledger down %v: %s, %q, want %q", ledgerDown, a.State, a.contextText(), want)
		}
	}
	r = StatusReport{Agents: []AgentStatus{{Name: "hub", State: string(contract.Unknown), Why: why, noSession: true, Note: held}}}
	r.settleEngineless(func(string) spec.Tri { return spec.No })
	if resting := r.quietEngine(); resting || r.Agents[0].State != string(contract.Unknown) || r.Agents[0].Note != held {
		t.Errorf("a ledger unread for another fault: %s, note %q, resting %v", r.Agents[0].State, r.Agents[0].Note, resting)
	}
}
