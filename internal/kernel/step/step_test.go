package step

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// limits is a step of a minute that is given a second to return.
func limits() Limits { return Limits{Limit: time.Minute, Grace: time.Second} }

// pass lets d of the bubble's clock go by.
func pass(d time.Duration) { <-time.After(d) }

// A panic in a goroutine a step starts, guarded as Go or as Guard guards it,
// ends the step with that panic, though the step's own work took it for a
// cancel, and the process runs on.
//
// What it costs when this fails: one fleet's fault ends the Engine, and
// every tool call of every fleet is refused.
func TestAPanicInAStepsGoroutineEndsTheStepAlone(t *testing.T) {
	t.Parallel()
	for name, start := range map[string]func(context.Context){
		"Go":    func(ctx context.Context) { Go(ctx, func() { panic("planted") }) },
		"Guard": func(ctx context.Context) { go Guard(ctx, func() error { panic("planted") })() },
	} {
		synctest.Test(t, func(t *testing.T) {
			err := Run(t.Context(), limits(), func(ctx context.Context) error {
				start(ctx)
				<-ctx.Done()
				return ctx.Err()
			})
			if p, ok := errors.AsType[*Panic](err); !ok || p.Value != "planted" || len(p.Stack) == 0 {
				t.Errorf("%s: the step ended with %v, want the planted panic", name, err)
			}
		})
	}
	if err := Run(t.Context(), limits(), func(context.Context) error { panic("its own") }); err == nil || err.Error() != "panicked: its own" {
		t.Errorf("a panic in the step itself: %v", err)
	}
}

// A step that ignores its end is left behind: Run returns once the act it
// had in flight ended, its lock is let go then and no sooner, and when the
// step is let go later it can act no more, nor take a lock.
//
// What it costs when this fails: a stalled round goes on after its fleet
// started again and starts an agent twice, or past the machine's cap, since
// another fleet has the room's lock by then.
func TestAStepLeftBehindCanNeverActAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		letGo, acted := make(chan struct{}), 0
		var unlocked, returned time.Duration
		began, late, after := time.Now(), 0, make(chan error, 2)
		l := limits()
		l.Late = func(n int) { late = n }
		err := Run(t.Context(), l, func(ctx context.Context) error {
			if _, err := Hold(ctx, func() { unlocked = time.Since(began) }); err != nil {
				t.Error(err)
			}
			Go(ctx, func() {
				_ = Act(ctx, func(context.Context) error { pass(2 * time.Minute); acted++; return nil })
			})
			<-letGo // deaf to ctx
			after <- Act(ctx, func(context.Context) error { acted++; return nil })
			_, err := Hold(ctx, func() {})
			after <- err
			return nil
		})
		returned = time.Since(began)
		if !errors.Is(err, ErrLeft) || late != 1 {
			t.Errorf("the stalled step: %v, %d acts told as in flight, want ErrLeft and 1", err, late)
		}
		if unlocked != 2*time.Minute || returned != 2*time.Minute {
			t.Errorf("the lock was let go at %s and Run returned at %s, want both at 2m0s, as the act ended", unlocked, returned)
		}
		close(letGo)
		for range 2 {
			if err := <-after; !errors.Is(err, ErrLeft) {
				t.Errorf("let go later, the step acts or takes a lock: %v", err)
			}
		}
		if acted != 1 {
			t.Errorf("%d acts were done, want the one in flight alone", acted)
		}
	})
}

// A step that ends in time gives its own error and lets its locks go once
// each, one that returns at its limit's end is still said as past it, and
// outside a step an act is simply done.
//
// What it costs when this fails: a good round reads as a fault and its fleet
// is held, or a person's command does nothing.
func TestAStepThatEndsInTimeIsItsOwnError(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		own, released := errors.New("its own"), 0
		err := Run(t.Context(), limits(), func(ctx context.Context) error {
			letGo, err := Hold(ctx, func() { released++ })
			if err != nil {
				return err
			}
			letGo()
			if _, err := Hold(ctx, func() { released++ }); err != nil { // never let go by the step
				return err
			}
			return Act(ctx, func(context.Context) error { return own })
		})
		if !errors.Is(err, own) || errors.Is(err, ErrLeft) || released != 2 {
			t.Errorf("the step: %v, %d locks let go, want its own error and 2", err, released)
		}
		if err := Run(t.Context(), limits(), func(ctx context.Context) error { <-ctx.Done(); return nil }); !errors.Is(err, ErrLeft) {
			t.Errorf("a step that heeds its limit: %v, want it said as past it", err)
		}
		if err := Act(t.Context(), func(context.Context) error { return own }); !errors.Is(err, own) {
			t.Errorf("an act outside a step: %v", err)
		}
	})
}

// Once a goroutine of a step panicked, the step acts no more, though its own
// work goes on with what that goroutine did not read, and the step's error
// is the panic, one that came after its context had ended included.
//
// What it costs when this fails: a session list that lost one home to a
// panic reads as no session there, and the round starts its agents again.
func TestAStepActsNoMoreOnceAGoroutinePanicked(t *testing.T) {
	t.Parallel()
	for name, first := range map[string]func(context.CancelFunc){
		"while it runs":            func(context.CancelFunc) {},
		"after it was told to end": func(stop context.CancelFunc) { stop() },
	} {
		synctest.Test(t, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			acted := false
			var refused error
			err := Run(ctx, limits(), func(ctx context.Context) error {
				var wg sync.WaitGroup
				broken := Guard(ctx, func() error { panic("planted") })
				wg.Go(func() {
					first(stop)
					_ = broken()
				})
				wg.Wait()
				refused = Act(ctx, func(context.Context) error { acted = true; return nil })
				return nil
			})
			if _, ok := errors.AsType[*Panic](refused); !ok || acted {
				t.Errorf("%s: the act after the panic: %v, done %v; want it refused by the panic", name, refused, acted)
			}
			if _, ok := errors.AsType[*Panic](err); !ok {
				t.Errorf("%s: the step ended with %v, want the panic", name, err)
			}
		})
	}
}

// A round run in its fleet's loop, a step with no limit, ends alone by its
// own panic, and the next round acts; once the loop itself has faulted, a
// round of it acts no more.
//
// What it costs when this fails: one bad round ends its fleet for good, or a
// fleet that was let go still starts agents from a round it had running.
func TestARoundEndsAloneAndActsOnlyWhileItsLoopMay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		acted := 0
		act := func(ctx context.Context) error { return Act(ctx, func(context.Context) error { acted++; return nil }) }
		err := Run(t.Context(), Limits{Grace: time.Second}, func(loop context.Context) error {
			pass(24 * time.Hour) // the loop has no limit of its own
			if err := Run(loop, limits(), func(context.Context) error { panic("a round's") }); err == nil {
				t.Error("the round's panic was not its error")
			}
			if err := Run(loop, limits(), act); err != nil || acted != 1 {
				t.Errorf("the round after it: %v, %d acts, want one", err, acted)
			}
			return Run(loop, limits(), func(round context.Context) error {
				_ = Guard(loop, func() error { panic("the loop's") })()
				if err := act(round); err == nil || acted != 1 {
					t.Errorf("a round of a loop that faulted: %v, %d acts, want it refused", err, acted)
				}
				return nil
			})
		})
		if p, ok := errors.AsType[*Panic](err); !ok || p.Value != "the loop's" {
			t.Errorf("the loop ended with %v, want its own panic", err)
		}
	})
}

// Outside a step a panic is not taken: it ends the process, as it did.
//
// What it costs when this fails: a person's command goes on with a list that
// lost a home, saying nothing, and starts an agent that runs.
func TestOutsideAStepAPanicIsNotTaken(t *testing.T) {
	t.Parallel()
	defer func() {
		if v := recover(); v != "planted" {
			t.Errorf("recovered %v, want the panic to pass Guard", v)
		}
	}()
	err := Guard(t.Context(), func() error { panic("planted") })()
	t.Errorf("Guard took the panic: %v", err)
}

// Every panic of a step is said: the first is its error, a second, and one
// of a goroutine that went on after the step was left, go to After.
//
// What it costs when this fails: a fault in a round left behind is seen by
// nobody, and the fleet it belongs to reads as healthy.
func TestEveryPanicOfAStepIsSaid(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex // After is called on the goroutine that panicked
		var after []any
		l := limits()
		l.After = func(p *Panic) {
			mu.Lock()
			defer mu.Unlock()
			after = append(after, p.Value)
		}
		err := Run(t.Context(), l, func(ctx context.Context) error {
			Go(ctx, func() { panic("first") })
			Go(ctx, func() { pass(100 * time.Millisecond); panic("second") })
			pass(time.Hour) // deaf to ctx
			panic("late")
		})
		if p, ok := errors.AsType[*Panic](err); !ok || p.Value != "first" || !errors.Is(err, ErrLeft) {
			t.Errorf("the step's error: %v, want the first panic and that it was left", err)
		}
		pass(2 * time.Hour)
		synctest.Wait()
		if len(after) != 2 || after[0] != "second" || after[1] != "late" {
			t.Errorf("told after: %v, want the second and the late one", after)
		}
	})
}

// A launch let in is followed by its record, though its step was left while
// it ran; the same write made on its own by then is refused, and so is one
// under the launch's context once the launch has ended.
//
// What it costs when this fails: an agent runs that no ledger line says was
// started, or a round left behind writes over the one after it.
func TestAnActsRecordIsPartOfIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		wrote := map[string]error{}
		write := func(ctx context.Context, what string) {
			wrote[what] = Act(ctx, func(context.Context) error { return nil })
		}
		done := make(chan struct{})
		err := Run(t.Context(), limits(), func(ctx context.Context) error {
			defer close(done)
			var launch context.Context
			err := Act(ctx, func(actx context.Context) error {
				launch = actx
				pass(2 * time.Minute) // past the limit and its grace
				write(ctx, "alone")
				write(actx, "its record")
				return nil
			})
			write(launch, "after it") //nolint:contextcheck // the ended act's context is what this holds
			return err
		})
		<-done
		if !errors.Is(err, ErrLeft) || wrote["its record"] != nil || !errors.Is(wrote["alone"], ErrLeft) || !errors.Is(wrote["after it"], ErrLeft) {
			t.Errorf("the step: %v; the writes: %v; want its record alone let in", err, wrote)
		}
	})
}

// Within tells a step's context, one run in another and one its cancel was
// taken from too, from a context of no step.
//
// What it costs when this fails: a write that waits as a hook's does inside a
// round gives up before the Engine has made the fleet's database.
func TestWithinTellsAStepsContext(t *testing.T) {
	t.Parallel()
	if Within(t.Context()) {
		t.Error("a context of no step is within one")
	}
	err := Run(t.Context(), Limits{}, func(ctx context.Context) error {
		if !Within(ctx) || !Within(context.WithoutCancel(ctx)) {
			t.Error("a step's context is within none")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A step left with an act that never ends is waited for no longer than
// Stuck: its error names the acts, no other act is let in, and the locks it
// holds stay held until that act has ended.
//
// What it costs when this fails: one hung write and the Engine's stop never
// ends; or a fleet's turn is let go under a launch still being made, and the
// agent is started twice.
func TestAStepWithAStuckActIsWaitedForNoLongerThanItsBound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		on, freed, late := make(chan struct{}), false, 0
		began := time.Now()
		var in context.Context
		err := Run(t.Context(), Limits{Limit: time.Minute, Grace: time.Second, Stuck: 5 * time.Second, Late: func(n int) { late = n }}, func(ctx context.Context) error {
			in = ctx
			if _, err := Hold(ctx, func() { freed = true }); err != nil {
				t.Error(err)
			}
			return Act(ctx, func(context.Context) error { <-on; return nil })
		})
		stuck, ok := errors.AsType[*Stuck](err)
		if !ok || stuck.Acts != 1 || !errors.Is(err, ErrLeft) || late != 1 {
			t.Fatalf("it ended %v, late told %d; want it left with one act stuck", err, late)
		}
		if took := time.Since(began); took != time.Minute+6*time.Second {
			t.Errorf("it was waited for %s, want its limit, its grace and its bound", took)
		}
		if err := Act(in, func(context.Context) error { return nil }); !errors.Is(err, ErrLeft) {
			t.Errorf("another act of it: %v, want it refused", err)
		}
		synctest.Wait()
		select {
		case <-stuck.Quiet:
			t.Error("it is quiet with an act in flight")
		default:
		}
		if freed {
			t.Error("its lock was let go with an act in flight")
		}
		close(on)
		<-stuck.Quiet
		if !freed {
			t.Error("its lock was not let go once the act ended")
		}
	})
}

// A step told by a piece of it that the piece ran past its own limit ends as
// one past its limit does, saying which, whether it returns in its grace or
// is left; outside a step there is none to end.
//
// What it costs when this fails: a hung round is never given up on, and its
// fleet has none until the Engine starts again.
func TestAStepEndsWhenAPieceOfItRanPastItsLimit(t *testing.T) {
	t.Parallel()
	for name, hangs := range map[string]bool{"it returns": false, "it hangs": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				on := make(chan struct{})
				err := Run(t.Context(), Limits{Grace: time.Second}, func(ctx context.Context) error {
					if !Overrun(ctx, "the round of 12:00") {
						t.Error("the step was not found")
					}
					<-ctx.Done()
					if hangs {
						<-on
					}
					return nil
				})
				if !errors.Is(err, ErrLeft) || !strings.Contains(err.Error(), "the round of 12:00") {
					t.Errorf("it ended %v, want it past its limit, naming the round", err)
				}
				close(on)
			})
		})
	}
	if Overrun(t.Context(), "a command") {
		t.Error("work outside a step was said to be ended")
	}
}

// Work of no step has its panic caught and handed back, with where it was,
// and work that ends well hands back none.
//
// What it costs when this fails: a panic in the ledger's replay ends the
// Engine and every fleet in it, or is lost and nothing says it.
func TestAPanicOfWorkOfNoStepIsHandedBack(t *testing.T) {
	t.Parallel()
	if p := Alone(func() { panic("planted") }); p == nil || p.Value != "planted" || len(p.Stack) == 0 {
		t.Errorf("the panic handed back is %+v, want the planted one with its stack", p)
	}
	if p := Alone(func() {}); p != nil {
		t.Errorf("work that ended well handed back %v", p)
	}
}
