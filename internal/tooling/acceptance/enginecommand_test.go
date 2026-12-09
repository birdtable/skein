//go:build cgo

package acceptance

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Command call, through the built programs: a person's skein engine
// stop --apply hands the running skein-engine the machine's stop Command
// over its socket, the Engine applies it and says it did, and the program
// ends of itself, with no signal sent to it.
//
// What it costs when this fails: the Command call passes against a door
// with a stand-in keeper, and a running Engine takes no command a person
// gives, or takes one and runs on.
func TestEngineStopIsACommandTheRunningEngineApplies(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine records its socket there
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	engine, _ := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	if r := run("engine", "stop", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "the Engine is stopped") {
		t.Fatalf("engine stop --apply: exit %d:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), engine.Out())
	}
	ended := make(chan int, 1)
	go func() { ended <- engine.Wait().Code }()
	select {
	case code := <-ended:
		if code != 0 {
			t.Errorf("the Engine ended %d after the stop Command:\n%s", code, engine.Out())
		}
	case <-ctx.Done():
		t.Fatalf("the Engine took the stop Command and runs on:\n%s", engine.Out())
	}
}

// A fleet Command, through the built programs: with the running
// skein-engine owning the fleet, its worker (the skein beside it) starts
// builder in its own round, and a person's park builder --apply hands the
// park to the Engine. The worker parks builder and says so, and the command
// closes nothing itself.
//
// What it costs when this fails: a command hands a Command no worker ever
// applies, or quietly applies it itself beside the worker, and the Engine
// is a door the fleet's work never goes through.
func TestAPersonsParkIsAppliedByTheEnginesWorker(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine records its socket there
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	engine, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	// the roster by its real path, which the command's park names: the Engine
	// owns a fleet by the file's path, and a temp folder under a link has two
	roster, err := filepath.EvalSymlinks(filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatalf("own tidy: %v\n%s", err, engine.Out())
	}
	// the worker asks for its Commands from its start, and its round starts
	// builder, which the Engine then holds a row for
	for {
		rows, err := client.AgentStates(ctx, "tidy")
		if err == nil && len(rows) == 1 && rows[0].Agent == "builder" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("tidy's worker started no builder within 2 minutes (%+v, %v):\n%s", rows, err, engine.Out())
		case <-time.After(100 * time.Millisecond):
		}
	}
	if c := calls(t, env); !strings.Contains(c, "new-session -d -s tidy_builder") {
		t.Fatalf("the worker's round started no session for builder:\n%s", c)
	}
	r := run("park", "builder", "--apply")
	if r.Code != 0 || !strings.Contains(r.Out(), "the Engine's worker applied it") || strings.Contains(r.Out(), "itself") {
		t.Fatalf("park builder --apply: exit %d, want the Engine's worker to park it:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), engine.Out())
	}
	if r := engine.Stop(); r.Code != 0 {
		t.Errorf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
}
