package cmd

import (
	"context"
	"path/filepath"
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
func TestAServedStartLetsTheTurnGoWhileItLaunches(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run and the launcher, the package's own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	noGates(t)
	slow := &slowLauncher{Launcher: p.fake, in: make(chan struct{}), gate: make(chan struct{})}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) { return slow, nil })

	var tookTurn, began bool
	var waited time.Duration
	var second int
	out, first := capture(t, func() int {
		done := make(chan int, 1)
		go func() { done <- startIn(serving(t.Context()), StartOptions{File: p.file, Name: "builder"}) }()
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
			second = startIn(serving(t.Context()), StartOptions{File: p.file, Name: "builder"})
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

// The rounds of a worker that takes Commands take the fleet's turn, and a
// person's command beside them in the same process does not: whose turn it is
// goes by the work, not by the process.
//
// What it costs when this fails: where one process holds the fleets' loops,
// a round applies in the middle of a Command's apply, or what a person runs
// beside it waits out a round it has no part in.
func TestAWorkersRoundTakesTheTurnAndAPersonsCommandBesideItDoesNot(t *testing.T) {
	p := newProject(t, parkRoster)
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
	cmds := &notKept{cmds: []spec.EngineCommand{{Command: spec.EngineSaysKept}}}
	swap(t, &EngineCommands, func(string) spec.EngineCommands { return cmds })
	held, ok := loop.Turn(t.Context(), "acme")
	if !ok {
		t.Fatal("no turn on a free fleet")
	}
	defer held()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	rounds := 0
	withCommands(ctx, fl, file, workerRounds(fl), func(ctx context.Context) int {
		rounds++
		if _, ok := turnWithin(ctx, "acme", 50*time.Millisecond); ok {
			t.Error("a worker's round went on while the fleet's turn was held")
		}
		if _, ok := turnWithin(t.Context(), "acme", 50*time.Millisecond); !ok { //nolint:contextcheck // a person's context, beside the round's and not under it
			t.Error("a person's command waited for the turn a worker beside it holds")
		}
		return 0
	})
	if rounds != 1 {
		t.Errorf("%d rounds ran, want one", rounds)
	}
}
