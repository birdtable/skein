package cmd

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// slowLauncher is the fake whose start waits for gate, saying on in that it
// has begun: a launch that takes as long as Superset's or a fresh worktree's.
type slowLauncher struct {
	*fakelauncher.Launcher
	in, gate chan struct{}
	once     sync.Once
}

func (s *slowLauncher) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	s.once.Do(func() { close(s.in) })
	<-s.gate
	return s.Launcher.Start(ctx, project, agent, c)
}

// A start the Engine's worker serves holds the fleet's turn to decide and to
// write what it did, not through its launch: while the launch runs, a round
// takes the turn at once, and a second start of the same agent launches
// nothing, its first start's claim read as a start in flight.
//
// What it costs when this fails: every round of the fleet, and every command
// that takes the turn, waits behind the slowest launch, 41 s of a 64 s round
// on a live fleet; without the claim, the round that runs meanwhile starts
// the agent a second time.
func TestAServedStartLetsTheTurnGoWhileItLaunches(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, the launcher and serving, the package's own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	noGates(t)
	serving.Store(true)
	t.Cleanup(func() { serving.Store(false) })
	slow := &slowLauncher{Launcher: p.fake, in: make(chan struct{}), gate: make(chan struct{})}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return slow, nil })

	var tookTurn, began bool
	var waited time.Duration
	var second int
	out, first := capture(t, func() int {
		done := make(chan int, 1)
		go func() { done <- Start(StartOptions{File: p.file, Name: "builder"}) }()
		select {
		case <-slow.in:
			began = true
		case code := <-done:
			return code
		case <-time.After(30 * time.Second):
		}
		if began {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			at := time.Now()
			release, ok := loop.Turn(ctx, "acme")
			waited = time.Since(at)
			cancel()
			tookTurn = ok
			release()
		}
		if tookTurn {
			second = Start(StartOptions{File: p.file, Name: "builder"})
		}
		close(slow.gate)
		return <-done
	})
	if !began {
		t.Fatalf("the start never launched: exit %d\n%s", first, out)
	}
	if !tookTurn {
		t.Fatalf("a round waited past 1 s for the turn while a served start launched\n%s", out)
	}
	if first != 0 || second != 0 || len(p.starts()) != 1 {
		t.Fatalf("first exit %d, second exit %d, launches %v: one launch wanted\n%s", first, second, p.starts(), out)
	}
	if !strings.Contains(strings.Join(strings.Fields(out), " "), plan.LaunchInFlight) {
		t.Errorf("the second start did not say the first is in flight\n%s", out)
	}
	t.Logf("a round took the turn in %s while the launch ran", waited.Round(time.Millisecond))
}
