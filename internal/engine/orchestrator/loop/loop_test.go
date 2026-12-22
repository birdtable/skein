package loop

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lines is a Say that keeps what it was told.
type lines []string

func (l *lines) say(format string, a ...any) { *l = append(*l, fmt.Sprintf(format, a...)) }

// The fleet's turn is one per project: a second taker waits until its
// context ends and gets nothing, another project's turn is its own, and a
// taker after the holder lets go gets it. A release made twice frees it
// once.
//
// What it costs when this fails: the worker's round and a Command it
// applies plan the same start from one world, and both run it.
func TestTheFleetsTurnIsOnePerProject(t *testing.T) {
	t.Parallel()
	held, ok := Turn(t.Context(), "acme-one")
	if !ok {
		t.Fatal("no turn on a free project")
	}
	waited, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, ok := Turn(waited, "acme-one"); ok {
		t.Error("a second taker got the held turn")
	}
	other, ok := Turn(t.Context(), "shop-one")
	if !ok {
		t.Error("shop's turn was refused while acme's was held")
	}
	other()
	held()
	held()
	again, ok := Turn(t.Context(), "acme-one")
	if !ok {
		t.Fatal("the turn was refused once its holder let go")
	}
	waited, cancel = context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, ok := Turn(waited, "acme-one"); ok {
		t.Error("a release made twice freed the turn twice")
	}
	again()
}

// End lets the fleet's turn go before it delivers, so a Command waiting
// for the turn is not held for the delivery.
//
// What it costs when this fails: a park or a start handed to the worker
// waits out the nudges of every idle agent.
func TestARoundsEndLetsTheTurnGoFirst(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var said lines
	release, _ := Turn(t.Context(), "acme-end")
	Nudges{}.End(t.Context(), release, Idle{Dirs: d, Project: "acme-end", Running: Running([]plan.Agent{{Name: "builder-2"}}, map[string]plan.Observed{}),
		WithYou: func(string) string { return "" }}, said.say)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	again, ok := Turn(ctx, "acme-end")
	if !ok {
		t.Errorf("the turn was still held after the round ended")
	}
	again()
	if len(said) != 0 {
		t.Errorf("a round with no agent running said %v", said)
	}
}

// Running is the agents held and alive, each with its state: a dead one, or
// one no launcher holds, is not nudged.
//
// What it costs when this fails: a round's end writes to the hook of a
// session that is gone, or skips one that runs idle with notes waiting.
func TestRunningIsTheHeldAndAlive(t *testing.T) {
	t.Parallel()
	agents := []plan.Agent{{Name: "hub"}, {Name: "builder-2"}, {Name: "builder-3"}, {Name: "builder-4"}}
	observed := map[string]plan.Observed{
		"hub":       {Held: true, State: "idle"},
		"builder-2": {Held: true, Dead: true, State: "idle"},
		"builder-3": {State: "idle"},
	}
	if got := Running(agents, observed); len(got) != 1 || got["hub"] != "idle" {
		t.Errorf("running %v, want hub idle alone", got)
	}
}
