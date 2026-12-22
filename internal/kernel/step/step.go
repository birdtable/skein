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
	in  *step // the step it was run in, nil for none
	end context.CancelCauseFunc

	mu     sync.Mutex
	left   bool
	fault  *Panic // the first panic of a goroutine of it
	told   bool   // Run has returned, with fault or without one
	after  func(*Panic)
	acts   int
	holds  map[int]func()
	next   int
	quiet  chan struct{} // closed once it is left and no act is in flight
	closed bool
}

func from(ctx context.Context) *step {
	s, _ := ctx.Value(key{}).(*step) //nolint:errcheck // nil is no step
	return s
}

// Limits are a step's.
type Limits struct {
	// Limit is how long a step may run, 0 for one with no end of its own, as
	// a fleet's loop, and Grace how long it has to return once its context
	// has ended.
	Limit, Grace time.Duration
	// Late, when not nil, is told that the step is left with acts of it still
	// in flight, which Run waits for: its fleet has no work until they end.
	Late func(acts int)
	// After, when not nil, is told each panic that Run's own error does not
	// say: one of a goroutine still running once Run has returned, or a second.
	After func(*Panic)
}

// Run runs do as a step and returns once it ended, with its error or the
// *Panic that ended it. Past l.Limit its context ends, which kills the
// children started under it; one that has not returned l.Grace later is left
// behind. Run returns only once no act of the step is in flight and its
// locks are let go, so its fleet's work is safe to start again; the error of
// a step past its limit is ErrLeft.
//
// A step run in another's, a round in its fleet's loop, ends alone, and acts
// only where the other may too.
func Run(ctx context.Context, l Limits, do func(context.Context) error) error {
	sctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	s := &step{in: from(ctx), end: end, after: l.After, holds: map[int]func(){}, quiet: make(chan struct{})}
	sctx = context.WithValue(sctx, key{}, s)
	done := make(chan error, 1)
	go func() { done <- Guard(sctx, func() error { return do(sctx) })() }()
	ended := func(err error) error {
		end(nil) // a goroutine it started and did not wait for ends too, and acts no more
		s.leave(l.Late)
		if p := s.failed(); p != nil {
			return p // a child's panic, which do may have taken for a cancel
		}
		return err
	}
	var over <-chan time.Time // nil never comes
	if l.Limit > 0 {
		timer := time.NewTimer(l.Limit)
		defer timer.Stop()
		over = timer.C
	}
	select {
	case err := <-done:
		return ended(err)
	case <-over:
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
	if p := s.failed(); p != nil && !errors.Is(why, p) {
		why = errors.Join(why, p)
	}
	return why
}

// Within is whether ctx is a step's, one a round or a Command runs in: a
// write there waits as a command's does, whatever process it is made in.
func Within(ctx context.Context) bool { return from(ctx) != nil }

// Guard is do for a goroutine of ctx's step, as errgroup's Go takes one: a
// panic in it ends the step, and is its error. Outside a step it is do, and a
// panic ends the process: nothing there would say that a read was lost.
func Guard(ctx context.Context, do func() error) func() error {
	s := from(ctx)
	if s == nil {
		return do
	}
	return func() (err error) {
		defer func() {
			if v := recover(); v != nil {
				p := &Panic{Value: v, Stack: debug.Stack()}
				s.fail(p)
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
// may still act. Nothing is done once the step is left, ErrLeft, or once a
// goroutine of it panicked, which is the error: what that one was to read is
// missing, and the step's own work can't tell. Outside a step, as in a
// command a person runs, it is do.
//
// An act made under the context do is given is part of this one, and is let
// in as long as this one runs: a launch let in is followed by its record,
// though the step was left between the two.
func Act(ctx context.Context, do func(context.Context) error) error {
	return from(ctx).act(ctx, do)
}

type actKey struct{}

// act is one act of a step let in, and the act it is part of.
type act struct {
	of   *step
	over bool // of.mu
	in   *act
}

// act is do as an act of s and of each step s was run in.
func (s *step) act(ctx context.Context, do func(context.Context) error) error {
	if s == nil {
		return do(ctx)
	}
	in, _ := ctx.Value(actKey{}).(*act) //nolint:errcheck // nil is part of no act
	a := &act{of: s, in: in}
	if err := s.enter(in); err != nil {
		return err
	}
	defer s.exit(a)
	return s.in.act(context.WithValue(ctx, actKey{}, a), do)
}

// enter counts an act of s in, or says why s has none: in is the act it is
// part of, nil for none.
func (s *step) enter(in *act) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for in != nil && in.of != s {
		in = in.in
	}
	if in == nil || in.over {
		switch {
		case s.left:
			return ErrLeft
		case s.fault != nil:
			return s.fault
		}
	}
	s.acts++
	return nil
}

func (s *step) exit(a *act) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a.over = true
	s.acts--
	s.settle()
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

// fail ends the step by p, its first panic, or tells after of one Run's error
// does not say.
func (s *step) fail(p *Panic) {
	s.mu.Lock()
	unsaid := s.told || s.fault != nil
	if !unsaid {
		s.fault = p
	}
	s.mu.Unlock()
	s.end(p)
	if unsaid && s.after != nil {
		s.after(p)
	}
}

// failed is the panic that ended the step, nil where none did, as Run
// returns: a later one is after's.
func (s *step) failed() *Panic {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.told = true
	return s.fault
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
