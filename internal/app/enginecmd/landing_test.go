package enginecmd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// tellsSoFar is a worker's Commands that hand it one Command, c1, and hold
// what they are told of it: so far, on so, which each call waits on where
// slow is set, then done.
type tellsSoFar struct {
	commands
	so   chan []spec.EngineAction
	slow chan struct{}
	err  error
}

func (c *tellsSoFar) Landed(ctx context.Context, id string, so []spec.EngineAction) error {
	if id != "c1" {
		return errors.New("told of " + id)
	}
	c.so <- so
	if c.slow != nil {
		select {
		case <-c.slow:
		case <-ctx.Done():
		}
	}
	return c.err
}

func oneCommand(t *testing.T, c *tellsSoFar) context.Context {
	t.Helper()
	ctx, end := context.WithCancel(t.Context())
	c.end = end
	c.answers = []func() (spec.EngineCommand, bool, error){func() (spec.EngineCommand, bool, error) {
		return spec.EngineCommand{ID: "c1", Command: "up"}, true, nil
	}}
	return ctx
}

// What a worker did so far is told the Engine while the Command is still
// being done, and a call that fails changes nothing of its answer.
//
// What it costs when this fails: a start of ten agents says nothing until
// the tenth, or fails because a word on the way was not taken.
func TestAWorkerTellsWhatLandedBeforeItIsDone(t *testing.T) {
	t.Parallel()
	hub, lead := spec.EngineAction{Action: "started hub"}, spec.EngineAction{Action: "started lead"}
	c := &tellsSoFar{so: make(chan []spec.EngineAction), err: errors.New("not taken")}
	Serve(oneCommand(t, c), c, "acme", Does{Do: func(ctx context.Context, _ spec.EngineCommand) spec.EngineApplied {
		all := []spec.EngineAction{}
		for _, x := range []spec.EngineAction{hub, lead} {
			all = append(all, x)
			Landed(ctx)(all)
			select {
			case so := <-c.so:
				if len(so) != len(all) || so[len(so)-1] != x {
					t.Errorf("told %+v, want %+v", so, all)
				}
			case <-time.After(10 * time.Second):
				t.Error("nothing told while the Command was being done")
			}
		}
		return spec.EngineApplied{Actions: all}
	}}, time.Millisecond, t.Logf)
	if len(c.done) != 1 || c.done[0].ID != "c1" || len(c.done[0].Actions) != 2 {
		t.Errorf("answered %+v, want c1 with both", c.done)
	}
}

// An Engine that does not take a word holds up neither the work nor its
// answer: the telling under way ends with the Command.
//
// What it costs when this fails: a slow Engine stops a start half way, or
// the caller waits its whole bound on work already done.
func TestASlowEngineHoldsUpNoCommand(t *testing.T) {
	t.Parallel()
	c := &tellsSoFar{so: make(chan []spec.EngineAction, 9), slow: make(chan struct{})}
	served := make(chan struct{})
	ctx := oneCommand(t, c)
	go func() {
		defer close(served)
		Serve(ctx, c, "acme", Does{Do: func(ctx context.Context, _ spec.EngineCommand) spec.EngineApplied {
			for range 9 {
				Landed(ctx)([]spec.EngineAction{{Action: "started hub"}})
			}
			return spec.EngineApplied{}
		}}, time.Millisecond, t.Logf)
	}()
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker waits on an Engine that takes no word")
	}
	if len(c.done) != 1 {
		t.Errorf("answered %d times, want once", len(c.done))
	}
	if Landed(t.Context()) != nil {
		t.Error("a Command nobody waits on has somebody to tell")
	}
}
