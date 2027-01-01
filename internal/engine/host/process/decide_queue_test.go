package process

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// asked is acme's database as the Engine has it: its decisions go through a
// client's queue to a skein-database that send stands in for.
type asked struct {
	decided
	c *databaseclient.Client
}

func (a *asked) PutDecision(ctx context.Context, d spec.Decision, events []spec.EventPut) error {
	return a.c.PutDecision(ctx, d, events)
}

func (a *asked) DenyDecision(ctx context.Context, d spec.Decision) error {
	return a.c.DenyDecision(ctx, d)
}

// A call a guard let through is refused inTime before its hook gives up where
// skein-database hangs, and at once where it is given up on, and its deny is
// sent right behind its allow once the database answers. A call no guard
// decides is answered meanwhile, waiting for nothing.
//
// What it costs when this fails: a push waits on a database that hangs until
// its hook gives up with no word of why, one goes through with nothing stored
// of it, the record says allow of a call that was refused, or every tool call
// of a fleet stops with its database.
func TestAGuardedCallIsRefusedWhereItsDecisionIsNotConfirmed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		away func(ctx context.Context) error // what a message meets while the database is away
		took time.Duration                   // until the refusal, by the bubble's clock
		late bool
	}{
		"it hangs":         {away: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, took: 5 * time.Second, late: true},
		"it can't be met":  {away: func(context.Context) error { return errors.New("nothing listens") }, took: 1500 * time.Millisecond},
		"the call is slow": {away: func(context.Context) error { <-time.After(5500 * time.Millisecond); return nil }, took: 5 * time.Second, late: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				back := make(chan struct{})
				var stored []string
				q := databaseclient.NewQueue(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
					select {
					case <-back:
					default:
						// The client gives a write two tries of 3 seconds.
						try, cancel := context.WithTimeout(ctx, 6*time.Second)
						defer cancel()
						if err := c.away(try); err != nil {
							return spec.DatabaseAnswer{}, err
						}
					}
					stored = append(stored, m.Name)
					return spec.DatabaseAnswer{}, nil
				}, 10)
				ctx, end := context.WithCancel(t.Context())
				defer end()
				go q.Run(ctx)
				fl := plainFleet(t, &bound{decided: acmeDB(), easy: true}, func(context.Context, spec.BindingRows) {})
				db := &asked{decided: acmeDB(), c: databaseclient.New(q.Send, "run")}
				fl.dbs["acme"] = db

				start := time.Now()
				ask := spec.HookAsk{ID: "q1", Event: "PreToolUse", Guard: "gate", Caller: spec.HookCaller{Project: "acme"}, By: start.Add(10 * time.Second)}
				a, err := fl.Decide(t.Context(), ask)
				if err == nil || a.Decision != "" || errors.Is(err, errTooLate) != c.late {
					t.Errorf("the guarded call: %+v, %v, want no answer, too late %t", a, err, c.late)
				}
				if took := time.Since(start); took != c.took {
					t.Errorf("refused after %s, want %s", took, c.took)
				}

				start = time.Now()
				ask.ID, ask.Guard, ask.By = "q2", "", start.Add(5*time.Second)
				if a, err := fl.Decide(t.Context(), ask); err != nil || a.Decision != spec.HookAllow || time.Since(start) != 0 {
					t.Errorf("a call no guard decides: %+v, %v after %s, want an answer at once", a, err, time.Since(start))
				}

				close(back)
				_, _ = q.Send(t.Context(), spec.DatabaseMessage{Name: "PutEvent"})
				<-time.After(3 * time.Minute)
				synctest.Wait() // the queue's goroutine has written what is read here
				if want := []string{"PutDecision", "DenyDecision", "PutEvent"}; !slices.Equal(stored, want) || q.Waiting() != 0 {
					t.Errorf("stored %q with %d waiting, want %q", stored, q.Waiting(), want)
				}
			})
		})
	}
}

// With the queue of writes full, an allow it took is still followed by its
// deny, past the most it holds. An allow it did not take is refused at once,
// with no deny: nothing of it can be stored, so the queue grows by no more
// than the allows it took.
//
// What it costs when this fails: the record says allow of a call that was
// refused, or a database away for long has the queue grow without an end.
func TestAnAllowAFullQueueTookIsStillDenied(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		back := make(chan struct{})
		var mu sync.Mutex // a read is sent by its caller, a write by the queue
		var stored []string
		q := databaseclient.NewQueue(func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			select {
			case <-back:
				mu.Lock()
				defer mu.Unlock()
				stored = append(stored, m.Name)
				return spec.DatabaseAnswer{}, nil
			default:
				return spec.DatabaseAnswer{}, errors.New("nothing listens")
			}
		}, 1)
		ctx, end := context.WithCancel(t.Context())
		defer end()
		go q.Run(ctx)
		fl := plainFleet(t, &bound{decided: acmeDB(), easy: true}, func(context.Context, spec.BindingRows) {})
		fl.dbs["acme"] = &asked{decided: acmeDB(), c: databaseclient.New(q.Send, "run")}
		for i, id := range []string{"q1", "q2", "q3"} {
			ask := spec.HookAsk{ID: id, Event: "PreToolUse", Guard: "gate", Caller: spec.HookCaller{Project: "acme"}, By: time.Now().Add(10 * time.Second)}
			if a, err := fl.Decide(t.Context(), ask); a.Decision != "" || errors.Is(err, spec.ErrQueueFull) != (i > 0) {
				t.Errorf("%s: %+v, %v, want it refused, for a full queue after the first", id, a, err)
			}
			if q.Waiting() != 2 {
				t.Errorf("%s: %d writes wait, want the first call's allow and its deny", id, q.Waiting())
			}
		}
		close(back)
		_, _ = q.Send(t.Context(), spec.DatabaseMessage{Name: "Bindings"}) // an event: it tries again
		<-time.After(time.Minute)
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"Bindings", "PutDecision", "DenyDecision"}; !slices.Equal(slices.Sorted(slices.Values(stored)), slices.Sorted(slices.Values(want))) {
			t.Errorf("sent %q, want %q", stored, want)
		}
	})
}

// A deciding the hook's limit cuts short is the Engine slow, in the words the
// hook's client knows it by, whatever the call it stopped ended on. One that
// fails with time left is its own error.
//
// What it costs when this fails: a tool call refused for want of time names a
// database's error instead, and its agent looks for a fault there is not.
func TestADecidingCutShortIsTheEngineSlow(t *testing.T) {
	t.Parallel()
	for name, slow := range map[string]bool{"cut short": true, "failed at once": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				fl := plainFleet(t, &bound{decided: acmeDB(), easy: true}, func(context.Context, spec.BindingRows) {})
				fl.decide = func(ctx context.Context, _ spec.HookAsk, _ spec.Fleet, _ PutEvent, _ spec.BindingRows) (spec.HookAnswer, error) {
					if slow {
						<-ctx.Done()
					}
					return spec.HookAnswer{}, errors.New("INTERRUPT Error: Interrupted!")
				}
				_, err := fl.Decide(t.Context(), spec.HookAsk{ID: "q1", Event: "PreToolUse", Guard: "gate", Caller: spec.HookCaller{Project: "acme"}, By: time.Now().Add(10 * time.Second)})
				if err == nil || errors.Is(err, spec.ErrEngineSlow) != slow || strings.HasPrefix(err.Error(), spec.ErrEngineSlow.Error()) != slow || !strings.Contains(err.Error(), "INTERRUPT") {
					t.Errorf("%v, want slow %t and the error it ended on", err, slow)
				}
			})
		})
	}
	if !errors.Is(errTooLate, spec.ErrEngineSlow) || !strings.HasPrefix(errTooLate.Error(), spec.ErrEngineSlow.Error()) {
		t.Errorf("%v, want it to open as the Engine slow", errTooLate)
	}
}
