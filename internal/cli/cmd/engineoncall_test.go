package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// oneCommand is the Engine's side of a worker on call, as a test sets it:
// its Commands in turn, then none, and each answer it was given.
type oneCommand struct {
	mu   sync.Mutex
	cmds []spec.EngineCommand
	done []spec.EngineApplied
}

func (o *oneCommand) Pending(context.Context, string, time.Duration) (spec.EngineCommand, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.cmds) == 0 {
		return spec.EngineCommand{}, false, nil
	}
	c := o.cmds[0]
	o.cmds = o.cmds[1:]
	return c, true, nil
}

func (o *oneCommand) Done(_ context.Context, a spec.EngineApplied) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.done = append(o.done, a)
	return nil
}

// A worker on call, for a fleet the Engine does not own, answers its
// fleet's Command and ends once none waits, with no round of its own: on a
// roster whose round would start hub, hub is not started, and nothing of
// the worker runs on after it.
//
// What it costs when this fails: a start on a fleet never handed over
// leaves a watch behind, its rounds starting what nobody asked for.
func TestAWorkerOnCallAnswersAndMakesNoRound(t *testing.T) { //nolint:paralleltest // serial: the worker takes the process's streams, and EngineCommands is the package's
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
	cmds := &oneCommand{cmds: []spec.EngineCommand{{ID: "c1", Command: names.Start, Args: map[string]string{"agent": "hub"}, Plan: "not this plan"}}}
	swap(t, &EngineCommands, func(string) spec.EngineCommands { return cmds })
	// the worker marks the process one (serving) for good: a test after
	// this one in the process would keep its round lock through a hand-off,
	// and its own worker wait on it
	t.Cleanup(func() { serving.Store(false) })
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	out, code := capture(t, func() int { return EngineOnCall(ctx, envDirs(t), EngineWorkerOptions{Fleet: file, OnCall: true}) })
	if code != 0 || ctx.Err() != nil {
		t.Errorf("the worker on call: exit %d, its time %v; want it ended of itself, 0:\n%s", code, ctx.Err(), out)
	}
	if len(cmds.done) != 1 || cmds.done[0].ID != "c1" {
		t.Errorf("answered %+v, want c1's", cmds.done)
	}
	if b := strings.Join(lines(t), "\n"); strings.Contains(b, "started hub") {
		t.Errorf("the worker on call made a round, and started hub:\n%s", b)
	}
}

// The Command a command hands on carries the environment a hand-over gives
// the Engine: a launcher's setting set in the caller's shell, and a PATH
// holding the caller's, for a worker on call to run in.
//
// What it costs when this fails: a worker on call starts a person's agent
// in the login service's environment, on another tmux or with no claude.
func TestTheCommandCarriesItsCallersEnvironment(t *testing.T) {
	t.Setenv("SKEIN_TMUX", "/opt/acme/tmux")
	t.Setenv("PATH", "/opt/acme/bin:/usr/bin:/bin")
	door := &fakeDoor{applied: func(spec.EngineCommand) (spec.EngineApplied, bool) { return spec.EngineApplied{}, true }}
	if code, _, out := handOff(t, door, ""); code != 0 || len(door.sent) != 1 {
		t.Fatalf("ended %d, %d sent:\n%s", code, len(door.sent), out)
	}
	env := door.sent[0].Env
	if env["SKEIN_TMUX"] != "/opt/acme/tmux" || !slices.Contains(filepath.SplitList(env["PATH"]), "/opt/acme/bin") {
		t.Errorf("the Command's environment: %v, want the caller's SKEIN_TMUX and its PATH", env)
	}
}
