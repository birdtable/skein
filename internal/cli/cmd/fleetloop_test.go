package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's loop in a process of several fleets is the fleet's worker by
// the environment its context carries, the process's naming none: it
// answers the fleet's Command, in that environment, and returns no error
// once it is told to end. It reads no CPU time, the process's being every
// fleet's. A roster that can't be opened is its error.
//
// What it costs when this fails: a fleet's Commands wait unanswered inside
// the Engine, or run in the Engine's own environment; or one fleet's rounds
// are said to cost what every fleet's did.
func TestAFleetsLoopAnswersInTheEnvironmentItsContextCarries(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	t.Setenv(engineFleetVar, "")
	t.Setenv("TMUX_TMPDIR", "/the/engine's")
	acme := spec.Fleet{Name: "acme", File: file, Env: map[string]string{"TMUX_TMPDIR": "/the/fleet's"}}
	vars := engine.WorkerEnv(os.Environ(), acme, engineFleetVar) // not a child's environment
	args := map[string]string{"agent": "hub", argConfig: envDirs(t).Config, argRuntimeHome: runtimeHome(t.Context(), envDirs(t).Home)}
	ran := make(chan string, 1)
	swapRun(t, names.VerbStart, func(ctx context.Context, _ string, _ map[string]string) int {
		e, err := environ.From(ctx)
		if err != nil {
			t.Error(err)
		}
		ran <- e.Get("TMUX_TMPDIR")
		return 0
	})
	cmds := &notKept{answered: make(chan spec.EngineApplied, 1), cmds: []spec.EngineCommand{{ID: "c1", Command: names.VerbStart, Args: args, Plan: "p"}}}
	swap(t, &EngineCommands, func(string) spec.EngineCommands { return cmds })
	swap(t, &OwnCPU, func() (time.Duration, error) {
		t.Error("the process's CPU time was read as the fleet's")
		return 0, nil
	})
	t.Cleanup(environ.MustBeCarried())

	ctx, cancel := context.WithTimeout(environ.With(t.Context(), filepath.Dir(file), vars), 20*time.Second)
	defer cancel()
	out, _ := capture(t, func() int {
		if err := FleetLoop(ctx, spec.Fleet{Name: "acme", File: "skein.toml"}); err == nil {
			t.Error("a roster by no full path was looped over")
		}
		done := make(chan error, 1)
		go func() { done <- FleetLoop(ctx, acme) }()
		select {
		case a := <-cmds.answered:
			if a.ID != "c1" || a.Declined != "" || a.Code != 0 {
				t.Errorf("answered %+v, want c1 done", a)
			}
			if got := <-ran; got != "/the/fleet's" {
				t.Errorf("the Command ran with TMUX_TMPDIR %q, want the fleet's", got)
			}
		case err := <-done:
			t.Errorf("the loop ended before it answered: %v", err)
			return 0
		case <-ctx.Done():
			t.Error("no Command was answered in time")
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
}
