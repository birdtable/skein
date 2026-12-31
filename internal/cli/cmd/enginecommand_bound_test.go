package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// firstSteps is a bound a loaded machine gets a Command's first steps done in, for
// a test where they must come before it.
const firstSteps = time.Second

// boundOf gives every Command of t's the bound limit, and its acts in flight
// stuck more.
func boundOf(t *testing.T, limit, stuck time.Duration) {
	t.Helper()
	swap(t, &commandLimits, func(spec.EngineCommand) step.Limits { return step.Limits{Limit: limit, Stuck: stuck} })
}

// answerOf is the next answer cmds was told back, failing t where none comes.
func answerOf(t *testing.T, cmds *notKept) spec.EngineApplied {
	t.Helper()
	select {
	case a := <-cmds.answered:
		return a
	case <-time.After(10 * time.Second):
		t.Fatal("no answer in 10s: the Command in hand keeps the worker")
		return spec.EngineApplied{}
	}
}

// A Command that never returns, its context's end unheard, is answered as
// failed past its bound, with what it did and that nothing more of it is
// applied; and the fleet's next Command is taken, and has the turn it held.
//
// What it costs when this fails: every later stop and pause of the fleet is
// refused, "no loop took it", until the round's limit ends the loop.
func TestACommandThatNeverReturnsIsAnsweredAndTheNextIsTaken(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entries and commandLimits
	boundOf(t, firstSteps, time.Second)
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	swapRun(t, names.VerbUp, func(ctx context.Context, _ string, _ map[string]string) int {
		loop.Turn(ctx, "bounded")
		tell(ctx, spec.EngineActionDone, "started hub", "")
		<-never
		return 0
	})
	turn := false
	swapRun(t, names.VerbPark, func(ctx context.Context, _ string, _ map[string]string) int {
		var release func()
		release, turn = loop.Turn(ctx, "bounded")
		release()
		return 0
	})
	cmds := &notKept{answered: make(chan spec.EngineApplied, 2), cmds: []spec.EngineCommand{{ID: "c1", Command: names.VerbUp, Fleet: "bounded"}, {ID: "c2", Command: names.VerbPark, Fleet: "bounded"}}}
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan struct{})
	go func() {
		defer close(served)
		enginecmd.Serve(ctx, cmds, "bounded", enginecmd.Does{Do: func(ctx context.Context, c spec.EngineCommand) spec.EngineApplied {
			return doCommand(ctx, "", c)
		}}, time.Millisecond, t.Logf)
	}()
	first := answerOf(t, cmds)
	if first.ID != "c1" || first.Code != ending.Code(ending.Failed) || len(first.Actions) != 2 || first.Actions[0].Action != "started hub" {
		t.Fatalf("the Command that never returns is answered %+v, want failed, with hub's start and why", first)
	}
	if x := first.Actions[1]; x.Outcome != spec.EngineActionFailed || !strings.Contains(x.Action, firstSteps.String()) || !strings.Contains(x.Reason, "named here, and nothing more of it is applied") {
		t.Errorf("its last action is %+v, want its bound, and what was and was not applied", x)
	}
	if next := answerOf(t, cmds); next.ID != "c2" || next.Code != 0 || !turn {
		t.Errorf("the next Command is answered %+v, its turn %t, want it done in the fleet's turn", next, turn)
	}
	cancel()
	<-served
}

// A Command cut off waiting for the fleet's turn, which a round holds, does
// nothing: it never goes on without the turn.
//
// What it costs when this fails: a start is made beside a round that starts
// the same agent, and two sessions share one worktree.
func TestACommandCutOffAsItWaitsForTheTurnActsOnNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry and commandLimits
	boundOf(t, 20*time.Millisecond, time.Second)
	release, _ := loop.Turn(t.Context(), "held")
	defer release()
	answered, tried := make(chan struct{}), make(chan error, 1)
	swapRun(t, names.VerbUp, func(ctx context.Context, _ string, _ map[string]string) int {
		if _, ok := loop.Turn(ctx, "held"); ok {
			t.Error("the Command has the turn a round holds")
		}
		<-answered // the read and the plan before its first act outlast the bound
		tried <- step.Act(ctx, func(context.Context) error { return nil })
		return 0
	})
	out := doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbUp})
	close(answered)
	if err := <-tried; !errors.Is(err, step.ErrLeft) {
		t.Errorf("its act past the bound: %v, want it refused", err)
	}
	if len(out.Actions) != 1 || !strings.Contains(out.Actions[0].Reason, "reported no action done, and nothing more of it is applied") {
		t.Errorf("answered %+v, want that nothing was done", out)
	}
}

// An act that does not end past the bound is said to be under way still, and
// the fleet's turn stays the Command's until it ends.
//
// What it costs when this fails: the caller reads that a start was not made
// which is made a minute later, or a round acts beside it.
func TestACommandStuckInAnActSaysSoAndKeepsTheTurn(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry and commandLimits
	boundOf(t, firstSteps, 20*time.Millisecond)
	ends := make(chan struct{})
	swapRun(t, names.VerbUp, func(ctx context.Context, _ string, _ map[string]string) int {
		loop.Turn(ctx, "stuck")
		_ = step.Act(ctx, func(context.Context) error { <-ends; return nil })
		return 0
	})
	out := doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbUp})
	if out.Code != ending.Code(ending.Failed) || len(out.Actions) != 1 || !strings.Contains(out.Actions[0].Reason, "may still land") {
		t.Errorf("answered %+v, want failed, its act may still land", out)
	}
	soon, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, ok := loop.Turn(soon, "stuck"); ok {
		t.Error("the turn is let go with an act of the Command's in flight")
	}
	close(ends)
	after, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	release, ok := loop.Turn(after, "stuck")
	if !ok {
		t.Fatal("the turn is held once the act has ended")
	}
	release()
}

// An act the bound cut off, a child killed with its Command, is said to be
// partly applied perhaps, and the Engine's log is given the stacks once.
//
// What it costs when this fails: a clone cut off half way is read as never
// begun, or nothing says where the Command hung.
func TestACommandCutOffInsideAnActSaysSo(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry, commandLimits and CommandStacks
	boundOf(t, firstSteps, 10*time.Second)
	stacks, logged := make(chan string, 2), make(chan struct{}, 2)
	CommandStacks = func(why string) { stacks <- why; logged <- struct{}{} }
	t.Cleanup(func() { CommandStacks = nil })
	swapRun(t, names.VerbUp, func(ctx context.Context, _ string, _ map[string]string) int {
		_ = step.Act(ctx, func(ctx context.Context) error {
			<-ctx.Done()
			<-logged                             // the bound was seen
			<-time.After(200 * time.Millisecond) // and the act counted in flight, as a killed child's is until it is reaped
			return ctx.Err()
		})
		return 0
	})
	out := doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbUp, Fleet: "acme"})
	if out.Code != ending.Code(ending.Failed) || len(out.Actions) != 1 || !strings.Contains(out.Actions[0].Reason, "may be partly applied") {
		t.Errorf("answered %+v, want failed, its act partly applied perhaps", out)
	}
	if why := <-stacks; !strings.Contains(why, "acme's up") || !strings.Contains(why, firstSteps.String()) || len(stacks) != 0 {
		t.Errorf("the stacks are for %q, want the Command and its bound, once", why)
	}
}

// The stacks are written by what was set as the Command was taken: the
// goroutine its bound starts is waited for by no one, so it reads no
// variable a later caller sets.
//
// What it costs when this fails: a test that sets CommandStacks is a race
// against every Command cut off before it, red now and then in a drain.
func TestACommandsStacksAreTheOnesSetAsItWasTaken(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry, commandLimits and CommandStacks
	boundOf(t, firstSteps, time.Second)
	stacks, wrote := make(chan string, 1), make(chan string, 1)
	CommandStacks = func(string) { stacks <- "as it was taken" }
	t.Cleanup(func() { CommandStacks = nil })
	swapRun(t, names.VerbUp, func(context.Context, string, map[string]string) int {
		CommandStacks = func(string) { stacks <- "set since" }
		wrote <- <-stacks
		return 0
	})
	doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbUp})
	if got := <-wrote; got != "as it was taken" {
		t.Errorf("the stacks were written by the one %s", got)
	}
}

// What a Command left behind goes on to say changes nothing of its answer,
// and tells its caller nothing.
//
// What it costs when this fails: the answer changes as it is sent, a race,
// or a later Command's caller is told of this one's agents.
func TestACommandLeftBehindTellsNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry and commandLimits
	boundOf(t, firstSteps, time.Second)
	answered, said := make(chan struct{}), make(chan struct{})
	landed := 0
	swapRun(t, names.VerbUp, func(ctx context.Context, _ string, _ map[string]string) int {
		a := commandOf(ctx)
		a.landed = func([]spec.EngineAction) { landed++ }
		told(ctx, enginecmd.Nudged("hub", ""))
		<-answered
		told(ctx, enginecmd.Nudged("builder", ""))
		tell(ctx, spec.EngineActionDone, "started builder", "")
		a.hasMoved()
		close(said)
		return 0
	})
	out := doCommand(t.Context(), "", spec.EngineCommand{Command: names.VerbUp})
	was := slices.Clone(out.Actions)
	close(answered)
	<-said
	if !slices.Equal(out.Actions, was) || len(was) != 2 || landed != 1 || len(out.Replan) != 0 {
		t.Errorf("answered %+v, told %d times, want hub's nudge and why alone, told once", out, landed)
	}
}

// A panic in a Command ends its fleet's loop, as it did before a Command was
// a step of its own.
//
// What it costs when this fails: a fault that lost a read is passed over, and
// the fleet's rounds go on from it.
func TestACommandsPanicStillEndsItsFleetsLoop(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry
	swapRun(t, names.VerbUp, func(context.Context, string, map[string]string) int { panic("a planted fault") })
	err := step.Run(t.Context(), step.Limits{}, func(ctx context.Context) error {
		doCommand(ctx, "", spec.EngineCommand{Command: names.VerbUp})
		return nil
	})
	if p, ok := errors.AsType[*step.Panic](err); !ok || !strings.Contains(p.Error(), "a planted fault") {
		t.Errorf("the loop ended %v, want the Command's panic", err)
	}
}

// Every Command the worker takes has a bound: at least what its caller waits
// for one action, and with its own wait where it has one, and short enough
// that its answer comes while the Engine still holds it.
//
// What it costs when this fails: a slow start is cut off while its caller
// waits for it, or a Command has no bound and keeps the fleet's worker.
func TestEveryCommandHasABoundItsCallerWaitsLessThan(t *testing.T) {
	t.Parallel()
	most := enginecmd.Bound(100)
	for name := range commandRuns {
		if got := commandBound(spec.EngineCommand{Command: name}); got < enginecmd.Bound(1) || got+commandStuck >= spec.EngineCommandHeld {
			t.Errorf("%s: %s", name, got)
		}
	}
	for _, tc := range []struct {
		command, wait string
		want          time.Duration
	}{
		{names.VerbUp, "", most},
		{names.VerbRelease, "", most}, // its wake starts an agent
		{lifeStart, "", most},
		{names.VerbPark, "", spec.EngineApplyEach},
		{names.VerbPark, "4m", spec.EngineApplyEach + 4*time.Minute},
		{names.VerbPark, "2000000h", most},
		{names.VerbPark, "-4m", spec.EngineApplyEach},
		{names.VerbPark, "soon", spec.EngineApplyEach},
	} {
		if got := commandBound(spec.EngineCommand{Command: tc.command, Args: map[string]string{argWait: tc.wait}}); got != tc.want {
			t.Errorf("%s --wait %q: %s, want %s", tc.command, tc.wait, got, tc.want)
		}
	}
}
