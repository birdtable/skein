//go:build cgo

package acceptance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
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
