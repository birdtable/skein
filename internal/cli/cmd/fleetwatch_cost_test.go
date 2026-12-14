package cmd

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
)

// A worker's round keeps what it cost, from its start to its rows sent:
// its wall time, its CPU time, what it allocated and what it asked of the
// ledger, and each of its steps in the order it ran them, with no timer of
// its own.
//
// What it costs when this fails: the worker's rounds say nothing of where
// their time went, and a step that grows with history is found by sampling
// the process after an install.
func TestAWorkersRoundKeepsWhatEachStepCost(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	cpu := time.Second
	cost := &engine.Rounds{Now: time.Now, CPU: func() (time.Duration, error) { cpu += time.Millisecond; return cpu, nil }}
	capture(t, func() int {
		// a watch runs its first round whatever its context, then stops on it
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return watchMeasured(ctx, fl, cost)
	})
	rounds := cost.Last()
	if len(rounds) != 1 {
		t.Fatalf("rounds kept: %+v", rounds)
	}
	r := rounds[0]
	if r.Why != "the watch started" || r.WallMS <= 0 || r.CPUMS == nil || *r.CPUMS != 1 || r.AllocBytes <= 0 {
		t.Errorf("the round: why %q, wall %v ms, cpu %v, allocated %d", r.Why, r.WallMS, r.CPUMS, r.AllocBytes)
	}
	var steps []string
	for _, s := range r.Steps {
		steps = append(steps, s.Step)
		if s.MS < 0 {
			t.Errorf("step %s took %v ms", s.Step, s.MS)
		}
	}
	if got, want := fmt.Sprint(steps), "[repairs config reading turn apply feed report rows]"; got != want {
		t.Errorf("steps %s, want %s", got, want)
	}
}
