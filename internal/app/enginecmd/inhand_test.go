package enginecmd

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// endsInHand is a worker's Commands that hand it one Command, then end
// the worker's context as the Engine's stop does, with that Command in
// hand, and note the context its answer was told back on.
type endsInHand struct {
	commands
	doneCtx error
}

func (c *endsInHand) Done(ctx context.Context, a spec.EngineApplied) error {
	c.doneCtx = ctx.Err()
	return c.commands.Done(ctx, a)
}

// A worker told to end while it does a Command finishes it and tells its
// answer back, neither on the ended context, and then asks for no other.
//
// What it costs when this fails: an Engine stop, a down or an up with a new
// environment ends a fleet's worker mid-Command, and the command that handed
// it waits its whole bound for an answer nobody sends, with the Command
// maybe applied.
func TestACommandInHandIsAnsweredPastTheWorkersEnd(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &endsInHand{}
	c.end = cancel
	c.answers = []func() (spec.EngineCommand, bool, error){
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c7", Command: "stop"}, true, nil
		},
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c8", Command: "park"}, true, nil
		},
	}
	var doCtx error
	Serve(ctx, c, "acme", Does{Do: func(inHand context.Context, _ spec.EngineCommand) spec.EngineApplied {
		cancel() // the Engine ends the worker now
		doCtx = inHand.Err()
		return spec.EngineApplied{Code: 0}
	}}, time.Millisecond, func(string, ...any) {})
	if doCtx != nil || c.doneCtx != nil {
		t.Errorf("the Command in hand was done on %v and answered on %v, want neither ended", doCtx, c.doneCtx)
	}
	if len(c.done) != 1 || c.done[0].ID != "c7" {
		t.Errorf("answered %+v, want c7's alone", c.done)
	}
	if len(c.answers) != 1 {
		t.Errorf("%d of its asks left, want c8 never asked for once the worker was ended", len(c.answers))
	}
}

// midApply is the Engine's Commands for a worker with one Command, c7: it
// says the fleet is kept, then hands c7 on and, once the worker is told to
// end, never again;
// Done notes whether the context it was given had ended.
type midApply struct {
	taken    bool
	doneCtx  chan error // the error of the context Done was called with
	answered chan spec.EngineApplied
}

func (m *midApply) Pending(ctx context.Context, _ string, kept bool, _ time.Duration) (spec.EngineCommand, bool, error) {
	if !kept {
		return spec.EngineCommand{Command: spec.EngineSaysKept}, true, nil
	}
	if m.taken {
		<-ctx.Done()
		return spec.EngineCommand{}, false, ctx.Err()
	}
	m.taken = true
	return spec.EngineCommand{ID: "c7", Command: "stop"}, true, nil
}

func (m *midApply) Landed(context.Context, string, []spec.EngineAction) error { return nil }

func (m *midApply) Done(ctx context.Context, a spec.EngineApplied) error {
	m.doneCtx <- ctx.Err()
	m.answered <- a
	return nil
}

// A worker told to end while another goroutine ends it mid-apply finishes
// the Command and tells the Engine what it did: do and Done run on a
// context the end does not cancel. Serve then stops asking.
//
// It fails when the end reaches the Command in hand: do's context has ended
// when it returns ("do ran on a context the worker's end cancelled") and
// Done is handed an ended one ("Done was called on a context the worker's end
// cancelled").
//
// What it costs when this fails: a down, an Engine stop and an up with a
// new environment end the worker mid-Command, and the caller waits its
// whole bound for an answer that was never given.
func TestAWorkerToldToEndFinishesTheCommandInHandAndAnswersIt(t *testing.T) {
	t.Parallel()
	ctx, end := context.WithCancel(t.Context())
	defer end()
	m := &midApply{doneCtx: make(chan error, 1), answered: make(chan spec.EngineApplied, 1)}
	applying, finish := make(chan struct{}), make(chan struct{})
	doCtx := make(chan error, 1)
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		Serve(ctx, m, "acme", Does{Do: func(c context.Context, _ spec.EngineCommand) spec.EngineApplied {
			close(applying)
			<-finish
			doCtx <- c.Err()
			return spec.EngineApplied{Code: 0}
		}}, time.Millisecond, func(string, ...any) {})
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

// The worker's rounds ending with a Command in hand do not end Work:
// it returns the rounds' answer once that Command is done and told back,
// so the worker's process never exits before its answer.
//
// It fails when Work returns as the rounds do: "returned with the
// Command in hand", its caller then waiting out the bound.
//
// What it costs when this fails: skein engine worker, told to end, exits
// mid-Command and nobody answers the command that handed it on.
func TestWorkReturnsOnceTheCommandInHandIsAnswered(t *testing.T) {
	t.Parallel()
	m := &midApply{doneCtx: make(chan error, 1), answered: make(chan spec.EngineApplied, 1)}
	applying, finish := make(chan struct{}), make(chan struct{})
	code := make(chan int, 1)
	go func() {
		code <- Work(t.Context(), func(asking context.Context, keeps func(bool)) {
			Serve(asking, m, "acme", Does{Do: func(context.Context, spec.EngineCommand) spec.EngineApplied {
				close(applying)
				<-finish
				return spec.EngineApplied{Code: 0}
			}, Keeps: keeps}, time.Millisecond, func(string, ...any) {})
		}, func(context.Context) int {
			<-applying
			return 3 // the rounds end while c7 is mid-apply
		})
	}()
	select {
	case <-code:
		t.Fatal("Work returned with the Command in hand")
	case <-time.After(100 * time.Millisecond):
	}
	close(finish)
	select {
	case got := <-code:
		if got != 3 || len(m.answered) != 1 {
			t.Errorf("Work returned %d with %d answers, want the rounds' 3 after c7's answer", got, len(m.answered))
		}
	case <-time.After(3 * time.Second):
		t.Error("Work did not return once the Command in hand was answered")
	}
}
