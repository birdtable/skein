package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// notKept is the Engine's side of a worker whose fleet it does not keep, as
// a test sets it: its Commands in turn, then none until the worker ends,
// and each answer it was given, on answered.
type notKept struct {
	mu       sync.Mutex
	cmds     []spec.EngineCommand
	answered chan spec.EngineApplied
}

func (o *notKept) Pending(ctx context.Context, _ string, _ bool, _ time.Duration) (spec.EngineCommand, bool, error) {
	o.mu.Lock()
	if len(o.cmds) > 0 {
		defer o.mu.Unlock()
		c := o.cmds[0]
		o.cmds = o.cmds[1:]
		return c, true, nil
	}
	o.mu.Unlock()
	<-ctx.Done()
	return spec.EngineCommand{}, false, nil
}

func (o *notKept) Landed(context.Context, string, []spec.EngineAction) error { return nil }

func (o *notKept) Done(_ context.Context, a spec.EngineApplied) error {
	o.answered <- a
	return nil
}

// The worker of a fleet the Engine does not keep answers each of its
// Commands in the environment of the Command's caller, two callers' in turn,
// puts its own back after each, and makes no round: on a roster whose round
// would start hub, hub is not started. It waits for the next Command until
// it is ended, and ends 0.
//
// What it costs when this fails: a start on a fleet never handed over
// leaves rounds behind it, starting what nobody asked for (R1), or starts an
// agent on the tmux of whoever typed the command before.
func TestTheWorkerOfAFleetNotKeptAnswersInItsCallersEnvironmentAndMakesNoRound(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	p.worktree(t, "hub")
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	t.Setenv(engineFleetVar, "acme") // the Engine started it
	// a caller's environment, as its command hands it on, with no
	// SKEIN_TMUX_TIMEOUT; the worker was started by one that had it
	t.Setenv("SKEIN_TMUX_TIMEOUT", "")
	callers := func(tmux string) map[string]string {
		env := launchdEnv(envDirs(t))
		env["TMUX_TMPDIR"] = tmux
		return env
	}
	one, none := callers("/one"), callers("")
	t.Setenv("TMUX_TMPDIR", "/the/worker's")
	t.Setenv("SKEIN_TMUX_TIMEOUT", "30s")
	var ran, process, commits []string
	forge := &runlog.FakeForge{}
	runs := nowline.Keeping(nowline.Runs{Repo: "acme/fleet", Folder: "docs/runs", Budget: time.Minute}, isolate.TempDir(t), "acme")
	swap(t, &logNowForge, func() spec.Forge { return forge })
	swapRun(t, names.VerbStart, func(ctx context.Context, _ string, _ map[string]string) int {
		e, err := environ.From(ctx)
		if err != nil {
			t.Error(err)
		}
		v, set := e.Lookup("TMUX_TMPDIR")
		_, timeout := e.Lookup("SKEIN_TMUX_TIMEOUT")
		ran = append(ran, fmt.Sprint(v, " ", set, " ", timeout))
		process = append(process, os.Getenv("TMUX_TMPDIR"))
		commits = append(commits, nowSent(ctx, t, forge, runs))
		return 0
	})
	args := map[string]string{"agent": "hub", argConfig: envDirs(t).Config, argRuntimeHome: runtimeHome(t.Context(), envDirs(t).Home)}
	cmds := &notKept{answered: make(chan spec.EngineApplied, 3), cmds: []spec.EngineCommand{
		{ID: "c1", Command: names.VerbStart, Args: args, Plan: "p", File: file, Env: one},
		{ID: "c2", Command: names.VerbStart, Args: args, Plan: "p", File: file, Env: none},
		{ID: "c3", Command: names.VerbStart, Args: args, Plan: "p"},
	}}
	swap(t, &EngineCommands, func(string) spec.EngineCommands { return cmds })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	out, _ := capture(t, func() int {
		done := make(chan error, 1)
		go func() { done <- FleetLoop(loopCtx(ctx, file), spec.Fleet{Name: "acme", File: file}) }()
		for _, id := range []string{"c1", "c2", "c3"} {
			select {
			case a := <-cmds.answered:
				if a.ID != id || a.Declined != "" || a.Code != 0 {
					t.Errorf("answered %+v, want %s done", a, id)
				}
			case err := <-done:
				t.Errorf("the loop ended (%v) before it answered %s", err, id)
				return 0
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("a loop told to end: %v, want none", err)
		}
		return 0
	})
	if t.Failed() {
		t.Logf("it wrote:\n%s", out)
	}
	if want := []string{"/one true false", " false false", "/the/worker's true true"}; !slices.Equal(ran, want) {
		t.Errorf("the Commands ran with TMUX_TMPDIR, whether it was set and whether SKEIN_TMUX_TIMEOUT was: %q, want %q: each its caller's alone, and one that carries none the worker's", ran, want)
	}
	if want := []string{"/the/worker's", "/the/worker's", "/the/worker's"}; !slices.Equal(process, want) {
		t.Errorf("the process had TMUX_TMPDIR %q while the Commands ran, want its own: another fleet's work beside a Command reads it", process)
	}
	if slices.Contains(commits, "") {
		t.Errorf("NOW lines written as %q, want each at once: a line held would be written later, by gh in whichever environment a Command left the worker in", commits)
	}
	if b := strings.Join(lines(t), "\n"); strings.Contains(b, "started hub") || strings.Contains(b, "the rounds started") {
		t.Errorf("the worker of a fleet not kept made a round:\n%s", b)
	}
}

// nowSent is the commit of a NOW line sent from a Command run with ctx: ""
// where the line is held for the worker's writer.
func nowSent(ctx context.Context, t *testing.T, forge spec.Forge, r nowline.Runs) string {
	t.Helper()
	_, commit, err := nowline.Send(ctx, forge, r, nowline.Ask{Who: "hub", Text: "a line", At: time.Date(2026, 12, 9, 3, 7, 0, 0, time.UTC)})
	if err != nil {
		t.Errorf("a NOW line: %v", err)
	}
	return commit
}

// A NOW line is held for the worker's writer only while the Engine keeps the
// fleet, which is while the writer runs: before, and once it no longer
// does, a line is written at once.
//
// What it costs when this fails: a line is held where no writer runs, and a
// quiet fleet's is never written, or the writer runs gh in the environment
// of a caller whose Command is being done.
func TestANowLineIsHeldOnlyWhileTheFleetIsKept(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	fl, _ := openFleetOn(t.Context(), file, "")
	if fl == nil {
		t.Fatal("the fleet did not open")
	}
	t.Setenv(engineFleetVar, "acme") // the Engine started it
	forge := &runlog.FakeForge{}
	swap(t, &logNowForge, func() spec.Forge { return forge })
	runs := nowline.Keeping(nowline.Runs{Repo: "acme/fleet", Folder: "docs/runs", Budget: time.Minute}, isolate.TempDir(t), "acme")
	var held []bool
	swapRun(t, names.VerbStart, func(ctx context.Context, _ string, _ map[string]string) int {
		held = append(held, nowSent(ctx, t, forge, runs) == "")
		return 0
	})
	args := map[string]string{"agent": "hub", argConfig: fl.Dirs.Config, argRuntimeHome: runtimeHome(t.Context(), fl.Dirs.Home)}
	start := func(id string) spec.EngineCommand {
		return spec.EngineCommand{ID: id, Command: names.VerbStart, Args: args, Plan: "p"}
	}
	cmds := &notKept{answered: make(chan spec.EngineApplied, 3), cmds: []spec.EngineCommand{
		start("c1"), {Command: spec.EngineSaysKept}, start("c2"), {Command: spec.EngineSaysNotKept}, start("c3"),
	}}
	swap(t, &EngineCommands, func(string) spec.EngineCommands { return cmds })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- withCommands(ctx, fl, file, loopCost(fl), func(ctx context.Context) int { <-ctx.Done(); return 0 })
	}()
	for _, id := range []string{"c1", "c2", "c3"} {
		select {
		case a := <-cmds.answered:
			if a.ID != id || a.Declined != "" {
				t.Fatalf("answered %+v, want %s done", a, id)
			}
		case <-ctx.Done():
			t.Fatalf("%s was not answered", id)
		}
	}
	cancel()
	<-done
	if want := []bool{false, true, false}; !slices.Equal(held, want) {
		t.Errorf("held before, while and after the fleet was kept: %v, want %v", held, want)
	}
}

// swapRun has the worker run command's Command by run, for t.
func swapRun(t *testing.T, command string, run func(context.Context, string, map[string]string) int) {
	t.Helper()
	was := commandRuns[command]
	commandRuns[command] = run
	t.Cleanup(func() { commandRuns[command] = was })
}

// The Command a command hands on carries the environment a hand-over gives
// the Engine: a launcher's setting set in the caller's shell, and a PATH
// holding the caller's, for the worker of a
// fleet the Engine does not keep to run it in.
//
// What it costs when this fails: a start puts a person's agent
// in the login service's environment, on another tmux or with no claude.
func TestTheCommandCarriesItsCallersEnvironment(t *testing.T) {
	t.Setenv("SKEIN_TMUX", "/opt/acme/tmux")
	bin := isolate.TempDir(t)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	door := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
	if code, _, out := handOff(t, door, ""); code != 0 || len(door.sent) != 1 {
		t.Fatalf("ended %d, %d sent:\n%s", code, len(door.sent), out)
	}
	env := door.sent[0].Env
	if env["SKEIN_TMUX"] != "/opt/acme/tmux" || !slices.Contains(filepath.SplitList(env["PATH"]), bin) {
		t.Errorf("the Command's environment: %v, want the caller's SKEIN_TMUX and its PATH", env)
	}
}
