package enginecmd

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// midApply is the Engine's Commands for a worker with one Command, c7: it
// hands c7 on the first ask and, once the worker is told to end, never again;
// Done notes whether the context it was given had ended.
type midApply struct {
	taken    bool
	doneCtx  chan error // the error of the context Done was called with
	answered chan spec.EngineApplied
}

func (m *midApply) Pending(ctx context.Context, _ string, _ time.Duration) (spec.EngineCommand, bool, error) {
	if m.taken {
		<-ctx.Done()
		return spec.EngineCommand{}, false, ctx.Err()
	}
	m.taken = true
	return spec.EngineCommand{ID: "c7", Command: "stop"}, true, nil
}

func (m *midApply) Done(ctx context.Context, a spec.EngineApplied) error {
	m.doneCtx <- ctx.Err()
	m.answered <- a
	return nil
}

// I1, H3: a worker told to end while it applies a Command finishes it and
// tells the Engine what it did: do and Done run on a context the end does
// not cancel. Serve then stops asking.
//
// It fails when the end reaches the Command in hand: do's context has ended
// when it returns ("do ran on a context the worker's end cancelled") and
// Done is handed an ended one ("Done was called on a context the worker's end
// cancelled").
//
// What it costs when this fails: a down, an Engine stop and an up on a fleet
// kept named end the owned worker mid-Command, and the caller waits five
// minutes for an answer that was never given.
func TestI1AWorkerToldToEndFinishesTheCommandInHandAndAnswersIt(t *testing.T) {
	t.Parallel()
	ctx, end := context.WithCancel(t.Context())
	defer end()
	m := &midApply{doneCtx: make(chan error, 1), answered: make(chan spec.EngineApplied, 1)}
	applying, finish := make(chan struct{}), make(chan struct{})
	doCtx := make(chan error, 1)
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		Serve(ctx, m, "acme", func(c context.Context, _ spec.EngineCommand) spec.EngineApplied {
			close(applying)
			<-finish
			doCtx <- c.Err()
			return spec.EngineApplied{Code: 0}
		}, time.Millisecond, func(string, ...any) {})
	}()
	<-applying
	end() // the worker is told to end while c7 is mid-apply
	close(finish)
	if err := <-doCtx; err != nil {
		t.Errorf("do ran on a context the worker's end cancelled (%v): the Command in hand is cut off", err)
	}
	select {
	case a := <-m.answered:
		if err := <-m.doneCtx; err != nil {
			t.Errorf("Done was called on a context the worker's end cancelled (%v): the answer is lost", err)
		}
		if a.ID != "c7" {
			t.Errorf("answered %+v, want c7's", a)
		}
	case <-time.After(3 * time.Second):
		t.Error("the Command in hand was never answered after the worker was told to end")
	}
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Error("Serve did not return after its end: it keeps asking")
	}
}
