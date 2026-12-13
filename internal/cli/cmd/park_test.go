package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

const parkRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[[agent]]
name     = "builder"
role     = "builder"
repo     = "me/acme"
worktree = "builder"
`

func heldParked(t *testing.T) (plan.Stop, bool) {
	t.Helper()
	path := holdsOf(envDirs(t), "acme")
	h, err := path.ReadStopped()
	if err != nil {
		t.Fatal(err)
	}
	s, ok := h["builder"]
	return s, ok && s.Reason == plan.Parked
}

// noGates fails the test on any read of a worktree: a park asks nothing of
// git, so it waits on no push and no gate.
func noGates(t *testing.T) {
	t.Helper()
	swap(t, &gitRead, func(context.Context, string) (gitread.State, error) {
		t.Error("a park read the worktree")
		return gitread.State{}, nil
	})
}

// A park closes an idle agent at its prompt in one step, asks no
// stand-down, reads no worktree and so pushes nothing; up --apply leaves it
// down, status says parked, and start NAME resumes the same conversation
// with its uncommitted change still in the worktree, as a note sent to it
// does.
//
// What it costs when this fails: putting an agent away costs a stand-down's
// NOW line, commit and push behind the repo's gates, minutes where a park
// takes seconds; or a parked agent comes back fresh and loses its context,
// or its unsaved work.
func TestAParkedAgentResumesWithItsConversationAndItsWork(t *testing.T) {
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
	p.session(t, map[string]string{"builder": "idle"})
	if err := os.WriteFile(filepath.Join(wt, "wip.txt"), []byte("half done"), 0o600); err != nil {
		t.Fatal(err)
	}
	noGates(t)

	dryRun(t, true)
	out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != 0 || !strings.Contains(out, "would park       builder  idle at its prompt: closes it with no stand-down") || p.closes() != 0 {
		t.Fatalf("dry: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if _, ok := heldParked(t); ok {
		t.Fatal("a dry run held it")
	}

	con.SetDryRun(false)
	// A park keeps the command's choice of home, for the resume
	defer defaultHomeBinding(t, id)()
	out, code = capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != 0 || !strings.Contains(out, "builder is parked: skein start builder --apply resumes it") || p.closes() != 1 {
		t.Fatalf("park: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if _, err := standdown.Read(envDirs(t), "acme", "builder"); !errors.Is(err, standdown.ErrNone) {
		t.Error("a park asked for a stand-down")
	}
	if _, ok := heldParked(t); !ok {
		t.Fatal("not held parked")
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "parked builder: parked at its prompt by operator") {
		t.Errorf("the run log:\n%s", got)
	}

	// Its claude has exited: the list no longer has it.
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || len(p.starts()) != 1 || !strings.Contains(out, plan.ParkedNote) {
		t.Fatalf("up --apply after the park: exit %d starts %v\n%s", code, p.starts(), out)
	}
	rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(rep.Agents) != 1 || rep.Agents[0].Note != plan.ParkedNote || rep.Agents[0].State != string(contract.Exited) {
		t.Errorf("status: exit %d %+v", code, rep.Agents)
	}

	out, code = capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 || len(p.starts()) != 2 || !strings.Contains(out, "parked; resume: its conversation") {
		t.Fatalf("start builder: exit %d starts %v\n%s", code, p.starts(), out)
	}
	if again, _ := readLaunched(envDirs(t), "acme", "builder"); again != id {
		t.Errorf("resumed %s, was %s", again, id)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "resumed builder") {
		t.Errorf("not resumed:\n%s", got)
	}
	if b, err := os.ReadFile(filepath.Join(wt, "wip.txt")); err != nil || string(b) != "half done" {
		t.Errorf("its uncommitted change: %q %v", b, err)
	}
	if _, ok := heldParked(t); ok {
		t.Error("start left it held parked")
	}

	// Parked again, a note sent to it resumes it too.
	p.session(t, map[string]string{"builder": "idle"})
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("park again: exit %d\n%s", code, out)
	}
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	if code != 0 || len(p.starts()) != 3 || !strings.Contains(out, "resume: its conversation, session ") {
		t.Fatalf("a note: exit %d starts %v\n%s", code, p.starts(), out)
	}
	if again, _ := readLaunched(envDirs(t), "acme", "builder"); again != id {
		t.Errorf("a note resumed %s, was %s", again, id)
	}
	if _, ok := heldParked(t); ok {
		t.Error("woken, and still held parked")
	}
}

// A park never closes a session that is working, mid tool call or
// waiting on a person, and writes no hold for it.
//
// What it costs when this fails: a park cuts a turn short, and the tool
// call it was in ends half done.
func TestAParkIsRefusedMidTurn(t *testing.T) {
	for _, st := range []string{"busy", "waiting"} {
		t.Run(st, func(t *testing.T) {
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			p.fake.Hold("acme", "builder")
			p.session(t, map[string]string{"builder": st})
			dryRun(t, false)
			noGates(t)
			out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
			if code != ending.Code(ending.Refused) || !strings.Contains(out, "not idle at its prompt. A park never closes a session mid turn") || p.closes() != 0 {
				t.Fatalf("exit %d closes %d\n%s", code, p.closes(), out)
			}
			if _, ok := heldParked(t); ok {
				t.Error("a refused park kept its hold")
			}
		})
	}
}

// park takes a declared agent's name, and refuses one that is not running.
//
// What it costs when this fails: park closes a session for a name the roster does not hold, or for one that is not running.
func TestAParkNeedsADeclaredAgentThatRuns(t *testing.T) {
	p := newProject(t, parkRoster)
	dryRun(t, false)
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "nobody"}) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "acme declares no agent called nobody") {
		t.Fatalf("undeclared: exit %d\n%s", code, out)
	}
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "builder is not running") {
		t.Fatalf("not running: exit %d\n%s", code, out)
	}
	if _, ok := heldParked(t); ok {
		t.Error("held")
	}
}

const twoTeams = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 6

[agents]
hub    = { kind = "lead", repo = "me/acme" }
lead-a = { kind = "lead", reports_to = "hub", repo = "me/acme" }
lead-b = { kind = "lead", reports_to = "hub", repo = "me/acme" }
a1     = { kind = "builder", reports_to = "lead-a", repo = "me/acme" }
b1     = { kind = "builder", reports_to = "lead-b", repo = "me/acme" }
`

// Leads manage their own agents (the operator's ruling): a lead parks,
// starts and stops the agents under it, and is refused on another team's,
// with who may; the top agent and a person act on anyone.
//
// What it costs when this fails: one lead parks or stops another team's
// worker mid ticket, and that team's lead finds it down with no word why.
func TestALeadActsOnlyOnTheAgentsUnderIt(t *testing.T) {
	p := newProject(t, twoTeams)
	for _, a := range []string{"a1", "b1"} {
		p.worktree(t, a)
		p.fake.Hold("acme", a)
	}
	p.session(t, map[string]string{"a1": "idle", "b1": "idle"})
	dryRun(t, false)
	t.Setenv("SKEIN_PROJECT", "acme")

	t.Setenv("SKEIN_AGENT", "lead-a")
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "a1"}) }); code != 0 || p.closes() != 1 {
		t.Fatalf("lead-a parks a1: exit %d closes %d\n%s", code, p.closes(), out)
	}
	refused := "lead-a may %s only itself and the agents under it, and b1 is not one: lead-b, hub (a top agent, no reports_to) or a person may %s it"
	for verb, run := range map[string]func() int{
		"park":  func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "b1"}) },
		"start": func() int { return Start(StartOptions{File: p.file, Name: "b1"}) },
		"stop":  func() int { return Stop(StopOptions{File: p.file, Name: "b1"}) },
	} {
		out, code := capture(t, run)
		if code != ending.Code(ending.Refused) || !strings.Contains(out, fmt.Sprintf(refused, verb, verb)) {
			t.Errorf("lead-a %ss b1: exit %d\n%s", verb, code, out)
		}
	}
	if out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) }); code != ending.Code(ending.Refused) || !strings.Contains(out, "lead-a may stop only itself") {
		t.Errorf("lead-a stops --all: exit %d\n%s", code, out)
	}
	if p.closes() != 1 {
		t.Fatalf("a refusal closed something: %d", p.closes())
	}

	t.Setenv("SKEIN_AGENT", "hub")
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "b1"}) }); code != 0 || p.closes() != 2 {
		t.Fatalf("hub parks b1: exit %d closes %d\n%s", code, p.closes(), out)
	}
}

// A park returns once the closed session's process has ended. The close
// returns when the window is closed and claude exits a moment later, and a
// send in that moment read the bound process running with no record, was
// refused as "state unknown" and held the note.
//
// What it costs when this fails: a note sent right after a park waits for
// the next send to be delivered.
func TestAParkWaitsForTheClosedProcessToEnd(t *testing.T) {
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)

	swap(t, &goneWithin, 5*time.Second)
	swap(t, &goneEvery, time.Millisecond)
	closed, looks, gone := 0, 0, false
	swap(t, &proc.StartOf, func(int) (string, error) {
		if p.closes() == 0 {
			return "a", nil // before the close: it runs
		}
		closed++
		if looks++; looks > 3 {
			gone = true
			return "", proc.ErrGone
		}
		return "a", nil // closed, and still exiting
	})
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("park: exit %d\n%s", code, out)
	}
	if !gone || closed < 4 {
		t.Errorf("the park returned with the process still running: %d looks after the close", closed)
	}
}

// A note that wakes a parked agent starts it, and until Claude writes
// the new session's record the agent is starting, in status and in the plan
// alike. Neither says it stopped unexpectedly.
//
// What it costs when this fails: a lead reads a woken agent as crashed in
// the half second before its record lands, and restarts or reports it.
func TestAWokenAgentIsStartingUntilItsRecordLands(t *testing.T) {
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("park: exit %d\n%s", code, out)
	}
	// Claude's list still has the parked session, its process ended.
	p.session(t, map[string]string{"builder": "idle"})
	swap(t, &proc.StartOf, func(int) (string, error) { return "", proc.ErrGone })
	if out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) }); code != 0 || len(p.starts()) != 2 {
		t.Fatalf("a note: exit %d starts %v\n%s", code, p.starts(), out)
	}

	// Its record has not landed: the list is still empty.
	rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(rep.Agents) != 1 || rep.Agents[0].State != string(contract.Starting) {
		t.Errorf("status: exit %d %+v", code, rep.Agents)
	}
	dryRun(t, true)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != 0 || strings.Contains(out, "stopped unexpectedly") || !strings.Contains(out, "running, starting") {
		t.Errorf("plan: exit %d\n%s", code, out)
	}
}

// parkedAfterExit parks builder after its process is read as running for the
// number of reads in exit past its close, with the transcript text given for its session, and returns what the
// park printed.
func parkedAfterExit(t *testing.T, exit int, text string) string {
	t.Helper()
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte(text), 0o600)
	p.session(t, map[string]string{"builder": "idle"})
	noGates(t)
	swap(t, &goneWithin, 10*time.Second)
	swap(t, &goneEvery, 10*time.Millisecond)
	reads := 0
	swap(t, &proc.StartOf, func(int) (string, error) {
		if p.closes() == 0 {
			return "a", nil
		}
		if reads++; reads <= exit {
			return "a", nil
		}
		return "", proc.ErrGone
	})
	out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != 0 {
		t.Fatalf("park: exit %d\n%s", code, out)
	}
	if rep, _ := ReadStatus(context.Background(), envDirs(t), p.file); len(rep.Agents) != 1 || strings.Contains(rep.Agents[0].Note+rep.Agents[0].State, "unknown") {
		t.Errorf("status right after the park: %+v", rep.Agents)
	}
	return out
}

// A park whose process takes two seconds to end returns after it has,
// so status and the watch never read the parked agent as unknown.
//
// What it costs when this fails: a lead reads a parked agent as unknown for
// the seconds its process takes to exit.
func TestAParkOfASlowExitLeavesNothingUnknown(t *testing.T) {
	if out := parkedAfterExit(t, 3, "{}\n"); !strings.Contains(out, "resumes it") {
		t.Errorf("park said %q", out)
	}
}

// The park's last line says how the agent comes up: a start that
// resumes says it resumes, and one that starts fresh, because its last
// context is past resume_max, says that and why.
//
// What it costs when this fails: a person parks a full agent, is told its
// conversation resumes, and finds it started fresh.
func TestAParkSaysHowTheNextStartComesUp(t *testing.T) {
	big := `{"sessionId":"s","type":"assistant","timestamp":"2026-10-21T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":900000,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"
	out := parkedAfterExit(t, 0, big)
	if strings.Contains(out, "resumes it") || !strings.Contains(out, "fresh: its last context") {
		t.Errorf("a park of a full agent said %q", out)
	}
}

// An agent that ended with /exit, its process exit 0 and no stand-down
// asked, reads the same in status and in the plan: it ended on its own, and
// neither calls it stopped unexpectedly.
//
// What it costs when this fails: status calls a finished agent a crash while
// the plan calls it done, and a lead restarts what ended well.
func TestAnAgentThatExitedZeroReadsTheSameInStatusAndThePlan(t *testing.T) {
	p := newProject(t, parkRoster)
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	id, _ := readLaunched(envDirs(t), "acme", "builder")
	tx := transcript.Path(p.claude, wt, id)
	_ = os.MkdirAll(filepath.Dir(tx), 0o700)
	_ = os.WriteFile(tx, []byte("{}\n"), 0o600)
	p.fake.Exit("acme", "builder", 0)
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(rep.Agents) != 1 || rep.Agents[0].State != string(contract.Exited) || strings.Contains(rep.Agents[0].Note, "unexpectedly") {
		t.Errorf("status: exit %d %+v", code, rep.Agents)
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if strings.Contains(out, "stopped unexpectedly") || !strings.Contains(out, "ended without a stand-down") {
		t.Errorf("plan:\n%s", out)
	}
}

// defaultHomeBinding binds builder to session id on the default home, with
// the command's choice, and returns the check that a park left it as it was.
// The roster runs on the default home, so the binding is from there: one from
// another home would be a move, which is fresh.
func defaultHomeBinding(t *testing.T, id string) func() {
	t.Helper()
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Project: "acme", Agent: "builder", SessionID: id, Home: "default", AccountBy: bound.AccountByCommand}); err != nil {
		t.Fatal(err)
	}
	return func() {
		if b, _ := bound.Read(t.Context(), envDirs(t), "acme", "builder"); b.AccountBy != bound.AccountByCommand || b.Home != "default" {
			t.Errorf("a park changed the binding: %+v", b)
		}
	}
}

// A park in the Engine's worker ends within parkWithin when a round holds
// the fleet's turn, as a busy fleet's round does for minutes. It says the
// agent is not parked and why, and leaves it as it was: no hold, no close.
//
// What it costs when this fails: a park waits out the worker's round, 150
// to 240 s on a busy fleet, and the stand-down that asked for it hangs
// with it.
func TestAParkGivesUpOnAHeldTurnInTime(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, parkWithin and serving, the package's own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	dryRun(t, false)
	noGates(t)
	serving.Store(true)
	t.Cleanup(func() { serving.Store(false) })
	held, ok := loop.Turn(t.Context(), "acme")
	if !ok {
		t.Fatal("no turn on a free fleet")
	}
	defer held()
	swap(t, &parkWithin, 200*time.Millisecond)

	done := make(chan struct{})
	var out string
	var code int
	go func() {
		out, code = capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the park waited out the round")
	}
	flat := strings.Join(strings.Fields(out), " ")
	if code != ending.Code(ending.Busy) || !strings.Contains(flat, "builder is not parked, and is left as it was: a round of acme held the fleet's turn past") || p.closes() != 0 {
		t.Fatalf("exit %d closes %d\n%s", code, p.closes(), out)
	}
	if _, ok := heldParked(t); ok {
		t.Error("a park that gave up kept its hold")
	}
}

// A park given a wait of its own waits that long for the fleet's turn and
// for what it reads, where the fixed 20 s gave up under load: here the
// fixed bound is 200 ms, a round holds the turn past it, and the park with
// a wait of seconds still closes the agent once the round lets go.
//
// What it costs when this fails: a park on a loaded machine is refused
// again and again, and the idle seat stays held while a queued start
// needs it.
func TestAParkWithAWaitOutlastsTheRoundThatHoldsTheTurn(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, parkWithin and serving, the package's own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	p.fake.Hold("acme", "builder")
	p.session(t, map[string]string{"builder": "idle"})
	dryRun(t, false)
	noGates(t)
	serving.Store(true)
	t.Cleanup(func() { serving.Store(false) })
	held, ok := loop.Turn(t.Context(), "acme")
	if !ok {
		t.Fatal("no turn on a free fleet")
	}
	swap(t, &parkWithin, 200*time.Millisecond)
	time.AfterFunc(700*time.Millisecond, held)

	out, code := capture(t, func() int {
		return Park(t.Context(), ParkOptions{File: p.file, Name: "builder", Wait: 20 * time.Second})
	})
	if code != 0 || p.closes() != 1 {
		t.Fatalf("exit %d closes %d\n%s", code, p.closes(), out)
	}
}

// The wait a park was given reaches the worker that applies it, and a park
// the Engine took and did not answer says it goes on and how to look.
//
// What it costs when this fails: --wait bounds the command and not the
// worker, which gives up at 20 s as before.
func TestAParksWaitIsHandedToTheWorker(t *testing.T) {
	t.Parallel()
	if got := parkWaitArg(90 * time.Second); got != "1m30s" {
		t.Errorf("wait arg %q", got)
	}
	if got := parkWaitArg(0); got != "" {
		t.Errorf("no wait is no arg, got %q", got)
	}
	if got := parkOptionsFrom("f", map[string]string{"agent": "builder", "wait": "1m30s"}); got.Wait != 90*time.Second || got.Name != "builder" {
		t.Errorf("options %+v", got)
	}
	if got := parkOptionsFrom("f", map[string]string{"agent": "builder"}); got.Wait != 0 {
		t.Errorf("options %+v", got)
	}
	if lock := parkLockFor(3 * time.Minute); lock <= 5*time.Second || lock > 3*time.Minute {
		t.Errorf("a long wait waits longer for the turn, got %s", lock)
	}
	if lock := parkLockFor(20 * time.Second); lock != 5*time.Second {
		t.Errorf("the default keeps its 5 s, got %s", lock)
	}
}
