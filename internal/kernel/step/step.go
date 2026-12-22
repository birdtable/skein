// Package step bounds one piece of a fleet's work in a process that works
// for several fleets: a round, or a Command. A panic in any of its
// goroutines ends the step and nothing else, and one that runs past its
// limit is left behind, unable to act from then on.
//
// A goroutine can't be ended from outside, so a step that is left may run
// on. What holds it is Act: every launch, stop, typed line and write goes
// through it, and it refuses once the step is left. A lock the step took is
// let go only when no act is in flight, so what the lock guards is never
// changed by two at once.
package step

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"
)

// ErrLeft is an act of a step that was left behind, or a step past its limit.
var ErrLeft = errors.New("the step ran past its limit and was left behind")

// A Panic is a panic recovered in one of a step's goroutines, with its stack.
type Panic struct {
	Value any
	Stack []byte
}

func (p *Panic) Error() string { return fmt.Sprintf("panicked: %v", p.Value) }

type key struct{}

// step is one Run's.
type step struct {
	end context.CancelCauseFunc

	mu     sync.Mutex
	left   bool
	acts   int
	holds  map[int]func()
	next   int
	quiet  chan struct{} // closed once it is left and no act is in flight
	closed bool
}

func from(ctx context.Context) *step {
	s, _ := ctx.Value(key{}).(*step)
	return s
}

// Limits are a step's.
type Limits struct {
	// Limit is how long a step may run, and Grace how long it has to return
	// once its context has ended.
	Limit, Grace time.Duration
	// Late, when not nil, is told that the step is left with acts of it still
	// in flight, which Run waits for: its fleet has no work until they end.
	Late func(acts int)
}

// Run runs do as a step and returns once it ended, with its error or the
// *Panic that ended it. Past l.Limit its context ends, which kills the
// children started under it; one that has not returned l.Grace later is left
// behind. Run returns only once no act of the step is in flight and its
// locks are let go, so its fleet's work is safe to start again; the error of
// a step past its limit is ErrLeft.
func Run(ctx context.Context, l Limits, do func(context.Context) error) error {
	sctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	s := &step{end: end, holds: map[int]func(){}, quiet: make(chan struct{})}
	sctx = context.WithValue(sctx, key{}, s)
	done := make(chan error, 1)
	go func() { done <- Guard(sctx, func() error { return do(sctx) })() }()
	ended := func(err error) error {
		end(nil) // a goroutine it started and did not wait for ends too, and acts no more
		s.leave(l.Late)
		if p, ok := errors.AsType[*Panic](context.Cause(sctx)); ok {
			return p // a child's panic, which do may have taken for a cancel
		}
		return err
	}
	timer := time.NewTimer(l.Limit)
	defer timer.Stop()
	select {
	case err := <-done:
		return ended(err)
	case <-timer.C:
		end(fmt.Errorf("%w (%s)", ErrLeft, l.Limit))
	case <-sctx.Done(): // told to stop, or a child panicked
	}
	why := context.Cause(sctx)
	wait := time.NewTimer(l.Grace)
	defer wait.Stop()
	select {
	case err := <-done:
		if err = ended(err); errors.Is(why, ErrLeft) {
			return errors.Join(why, err)
		}
		return err
	case <-wait.C:
	}
	s.leave(l.Late)
	if !errors.Is(why, ErrLeft) {
		why = errors.Join(ErrLeft, why)
	}
	return why
}

// Guard is do for a goroutine of ctx's step, as errgroup's Go takes one: a
// panic in it ends the step, and is its error. Outside a step the panic is
// still recovered, and is the error.
func Guard(ctx context.Context, do func() error) func() error {
	return func() (err error) {
		defer func() {
			if v := recover(); v != nil {
				p := &Panic{Value: v, Stack: debug.Stack()}
				if s := from(ctx); s != nil {
					s.end(p)
				}
				err = p
			}
		}()
		return do()
	}
}

// Go runs do in a goroutine of ctx's step, guarded as Guard guards one.
func Go(ctx context.Context, do func()) {
	go func() { _ = Guard(ctx, func() error { do(); return nil })() }() //nolint:errcheck // a panic has ended the step, which says it
}

// Act runs do, a launch, a stop, a typed line or a write, where ctx's step
// may still act, and is ErrLeft with nothing done once the step is left.
// Outside a step, as in a command a person runs, it is do.
func Act(ctx context.Context, do func() error) error {
	s := from(ctx)
	if s == nil {
		return do()
	}
	s.mu.Lock()
	if s.left {
		s.mu.Unlock()
		return ErrLeft
	}
	s.acts++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.acts--
		s.settle()
	}()
	return do()
}

// Hold gives ctx's step a lock it took: release runs once, at the call of
// the func returned or, where the step is left first, when no act of it is
// in flight. On a step already left it runs at once, with ErrLeft.
func Hold(ctx context.Context, release func()) (letGo func(), err error) {
	s := from(ctx)
	if s == nil {
		return sync.OnceFunc(release), nil
	}
	once := sync.OnceFunc(release)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left {
		once()
		return func() {}, ErrLeft
	}
	id := s.next
	s.next++
	s.holds[id] = once
	return func() {
		s.mu.Lock()
		delete(s.holds, id)
		s.mu.Unlock()
		once()
	}, nil
}

// leave has every later act refused, and waits for those in flight, telling
// late of them.
func (s *step) leave(late func(acts int)) {
	s.mu.Lock()
	s.left = true
	acts := s.acts
	s.settle()
	s.mu.Unlock()
	if acts > 0 && late != nil {
		late(acts)
	}
	<-s.quiet
}

// settle lets the locks go once the step is left with no act in flight. The
// caller holds mu.
func (s *step) settle() {
	if !s.left || s.acts > 0 || s.closed {
		return
	}
	s.closed = true
	for _, release := range s.holds {
		release()
	}
	clear(s.holds)
	close(s.quiet)
}
