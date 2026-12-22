package step

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

var limits = Limits{Limit: time.Minute, Grace: time.Second}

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
		"Guard": func(ctx context.Context) { go Guard(ctx, func() error { panic("planted") })() }, //nolint:errcheck // the step says it
	} {
		synctest.Test(t, func(t *testing.T) {
			err := Run(t.Context(), limits, func(ctx context.Context) error {
				start(ctx)
				<-ctx.Done()
				return ctx.Err()
			})
			if p, ok := errors.AsType[*Panic](err); !ok || p.Value != "planted" || len(p.Stack) == 0 {
				t.Errorf("%s: the step ended with %v, want the planted panic", name, err)
			}
		})
	}
	if err := Run(t.Context(), limits, func(context.Context) error { panic("its own") }); err == nil || err.Error() != "panicked: its own" {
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
		l := limits
		l.Late = func(n int) { late = n }
		err := Run(t.Context(), l, func(ctx context.Context) error {
			if _, err := Hold(ctx, func() { unlocked = time.Since(began) }); err != nil {
				t.Error(err)
			}
			Go(ctx, func() {
				_ = Act(ctx, func() error { time.Sleep(2 * time.Minute); acted++; return nil }) //nolint:errcheck // it was let in
			})
			<-letGo // deaf to ctx
			after <- Act(ctx, func() error { acted++; return nil })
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
		err := Run(t.Context(), limits, func(ctx context.Context) error {
			letGo, err := Hold(ctx, func() { released++ })
			if err != nil {
				return err
			}
			letGo()
			if _, err := Hold(ctx, func() { released++ }); err != nil { // never let go by the step
				return err
			}
			return Act(ctx, func() error { return own })
		})
		if !errors.Is(err, own) || errors.Is(err, ErrLeft) || released != 2 {
			t.Errorf("the step: %v, %d locks let go, want its own error and 2", err, released)
		}
		if err := Run(t.Context(), limits, func(ctx context.Context) error { <-ctx.Done(); return nil }); !errors.Is(err, ErrLeft) {
			t.Errorf("a step that heeds its limit: %v, want it said as past it", err)
		}
		if err := Act(t.Context(), func() error { return own }); !errors.Is(err, own) {
			t.Errorf("an act outside a step: %v", err)
		}
	})
}
