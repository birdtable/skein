package databaseclient_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Writes made while the database is not reached arrive in their order once it
// is, a refused one is set aside and not sent again, and a full queue takes no
// more.
//
// What it costs when this fails: a row is lost in a break, or a newer one is
// written over by an older one.
func TestAfterABreakTheUnconfirmedWritesGoFirst(t *testing.T) {
	t.Parallel()
	var (
		mu     sync.Mutex
		down   = true
		stored []uint64
		tries  int
		failed = make(chan struct{}, 1)
	)
	q := databaseclient.NewQueue(func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			select {
			case failed <- struct{}{}:
			default:
			}
			return spec.DatabaseAnswer{}, databaseclient.ErrNoAnswer
		}
		tries++
		if m.Number == 2 {
			return spec.DatabaseAnswer{Refused: &spec.DatabaseRefusal{Text: "not this one"}}, nil
		}
		stored = append(stored, m.Number)
		return spec.DatabaseAnswer{}, nil
	}, 3)

	// a caller that does not wait leaves its write in the queue
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	write := func(ctx context.Context, n uint64) (spec.DatabaseAnswer, error) {
		return q.Send(ctx, spec.DatabaseMessage{Name: "PutProject", Run: "run", Number: n})
	}
	for n := range uint64(3) {
		if _, err := write(gone, n+1); !errors.Is(err, context.Canceled) {
			t.Fatalf("write %d to a database that is not reached: %v", n+1, err)
		}
	}
	if _, err := write(gone, 4); !errors.Is(err, spec.ErrQueueFull) {
		t.Errorf("a fourth write into a queue of three: %v", err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go q.Run(ctx)
	<-failed
	<-failed // it tries again
	mu.Lock()
	down = false
	mu.Unlock()
	// room for one more once the first is answered
	for q.Waiting() == 3 {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		runtime.Gosched()
	}
	if a, err := write(ctx, 5); err != nil || a.Refused != nil {
		t.Fatalf("a write after the break: %+v, %v", a, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(stored, []uint64{1, 3, 5}) || tries != 4 {
		t.Errorf("stored %v in %d tries, want 1, 3, 5 in 4", stored, tries)
	}
	if aside := q.SetAside(); len(aside) != 1 || aside[0].Message.Number != 2 || aside[0].Why != "not this one" {
		t.Errorf("set aside: %+v", aside)
	}
}

// A start refused for the binding in its way is its caller's to decide
// again, so it is not set aside, and the caller is told which binding that
// is. Where the caller had stopped waiting nobody decides it, and it is.
//
// What it costs when this fails: each start decided again counts as a write
// lost, or one that nobody decided is lost and shown nowhere.
func TestAStartRefusedForABindingIsSetAsideOnlyWhereItsCallerLeft(t *testing.T) {
	t.Parallel()
	held := spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-b"}
	q := databaseclient.NewQueue(func(context.Context, spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		return spec.DatabaseAnswer{Refused: spec.RefusalOf(&spec.BindingInTheWay{Agent: "hub", Held: &held})}, nil
	}, 2)
	c := databaseclient.New(q.Send, "run")
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.BindSession(gone, spec.SessionBind{Event: spec.SpoolEvent{ID: "left"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("a caller that does not wait is told %v", err)
	}
	go q.Run(t.Context())
	err := c.BindSession(t.Context(), spec.SessionBind{Event: spec.SpoolEvent{ID: "waits"}})
	if way, ok := errors.AsType[*spec.BindingInTheWay](err); !ok || way.Held == nil || way.Held.SessionID != "s-b" {
		t.Errorf("the caller that waits is told %v, want s-b in its way", err)
	}
	if aside := q.SetAside(); len(aside) != 1 || aside[0].Message.Number != 1 {
		t.Errorf("set aside: %+v, want the first start alone", aside)
	}
}

// A database that does not answer is tried a few times, the reason is said
// once, and after that one try per event, and one a minute without any, until
// it answers: what is queued stays.
//
// What it costs when this fails: a dead database is called without end and
// nobody is told, or the writes that waited for it are sent only once
// something else asks the database, which in a fleet at rest nothing does.
func TestTheQueueStopsTryingAndTriesAgainAtTheNextEvent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var (
			down  = true
			tries int
			said  []string
		)
		q := databaseclient.NewQueue(func(context.Context, spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			tries++
			if down {
				return spec.DatabaseAnswer{}, databaseclient.ErrNoAnswer
			}
			return spec.DatabaseAnswer{}, nil
		}, 2)
		q.Say = func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) }
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go q.Run(ctx)
		gone, cancel := context.WithCancel(t.Context())
		cancel()
		write := func(n uint64) {
			_, _ = q.Send(gone, spec.DatabaseMessage{Name: "PutProject", Run: "run", Number: n})
			<-time.After(10 * time.Second) // the bubble's clock: past every quick wait between tries
			synctest.Wait()
		}
		waited := make(chan error, 1)
		go func() {
			_, err := q.Send(ctx, spec.DatabaseMessage{Name: "PutProject", Run: "run", Number: 1})
			waited <- err
		}()
		if err := <-waited; !errors.Is(err, databaseclient.ErrNoAnswer) {
			t.Fatalf("a caller that waits is told %v", err)
		}
		synctest.Wait()
		if tries != 5 || len(said) != 1 || !strings.Contains(said[0], databaseclient.ErrNoAnswer.Error()) || q.Waiting() != 1 {
			t.Fatalf("after %d tries, %d waiting, said %q", tries, q.Waiting(), said)
		}
		write(2)
		if tries != 6 || len(said) != 1 || q.Waiting() != 2 {
			t.Fatalf("an event while it is down: %d tries, %d waiting, said %q", tries, q.Waiting(), said)
		}
		<-time.After(3 * time.Minute)
		synctest.Wait()
		if tries != 9 || len(said) != 1 || q.Waiting() != 2 {
			t.Fatalf("three minutes with no event: %d tries, %d waiting, said %q", tries, q.Waiting(), said)
		}
		down = false
		write(3) // the queue is full, and the event still counts
		if tries != 11 || q.Waiting() != 0 || len(said) != 2 {
			t.Fatalf("an event once it answers: %d tries, %d waiting, said %q", tries, q.Waiting(), said)
		}
	})
}

// A request is answered while a round of transcripts' facts and an event taken
// in from its file are still being written, and the requests keep their order.
//
// What it costs when this fails: every hook's event waits behind a round of
// facts, which takes seconds, so each tool call of the fleet stands still
// for as long.
func TestNoRequestWaitsBehindFactsOrATakenInEvent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const round = 3 * time.Second
		var (
			mu     sync.Mutex
			stored []string
		)
		q := databaseclient.NewQueue(func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			if m.Name == "PutFacts" || m.Name == "PutEventLater" {
				<-time.After(round)
			}
			mu.Lock()
			defer mu.Unlock()
			stored = append(stored, fmt.Sprintf("%s %d", m.Name, m.Number))
			return spec.DatabaseAnswer{}, nil
		}, 10)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go q.Run(ctx)
		began := time.Now()
		send := func(name string, n uint64) <-chan time.Duration {
			took := make(chan time.Duration, 1)
			go func() {
				if _, err := q.Send(ctx, spec.DatabaseMessage{Name: name, Run: "run", Number: n}); err != nil {
					t.Errorf("%s %d: %v", name, n, err)
				}
				took <- time.Since(began)
			}()
			synctest.Wait()
			return took
		}
		facts, event := send("PutFacts", 1), send("PutEventLater", 2)
		for n, name := range []string{"PutEvent", "PutDecision", "PutEvent"} {
			if took := <-send(name, uint64(n)+3); took != 0 {
				t.Errorf("%s was answered after %s, want at once", name, took)
			}
		}
		if took := <-facts; took != round {
			t.Errorf("the facts were answered after %s, want %s", took, round)
		}
		if took := <-event; took != round {
			t.Errorf("the taken in event was answered after %s, want %s: it waits for no facts", took, round)
		}
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"PutEvent 3", "PutDecision 4", "PutEvent 5"}; len(stored) != 5 || !slices.Equal(stored[:3], want) {
			t.Errorf("stored %v, want %v first", stored, want)
		}
	})
}

// Facts that are not answered stop only their own lane: a request goes on,
// and what is said names the facts.
//
// What it costs when this fails: a hook's event is given up on, and its tool
// call refused, for a round of facts that took too long.
func TestFactsThatAreNotAnsweredHoldNoRequest(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var said []string
		q := databaseclient.NewQueue(func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			if m.Name == "PutFacts" {
				return spec.DatabaseAnswer{}, databaseclient.ErrNoAnswer
			}
			<-time.After(time.Millisecond)
			return spec.DatabaseAnswer{}, nil
		}, 10)
		q.Say = func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) }
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go q.Run(ctx)
		failed := make(chan error, 1)
		go func() {
			_, err := q.Send(ctx, spec.DatabaseMessage{Name: "PutFacts", Run: "run", Number: 1})
			failed <- err
		}()
		var err error
		for n := uint64(2); err == nil; n++ {
			if _, e := q.Send(ctx, spec.DatabaseMessage{Name: "PutEvent", Run: "run", Number: n}); e != nil {
				t.Fatalf("event %d, while the facts are not answered: %v", n, e)
			}
			select {
			case err = <-failed:
			default:
			}
		}
		if !errors.Is(err, databaseclient.ErrNoAnswer) {
			t.Errorf("the facts' caller is told %v", err)
		}
		synctest.Wait()
		if len(said) != 1 || !strings.Contains(said[0], "1 writes of transcripts' facts wait") || q.Waiting() != 1 {
			t.Errorf("%d waiting, said %q, want the one write of facts named", q.Waiting(), said)
		}
	})
}

// A panic as a write is sent ends neither the process nor its lane: the write
// is set aside and its caller told at once, it is said with where it panicked,
// and the writes behind it and those of the other lanes are answered.
//
// What it costs when this fails: one bad write ends the Engine, and every tool
// call of every fleet on the machine is refused; or the writes behind it wait
// for ever, and nothing says so.
func TestAPanicInOneLaneHoldsNoWrite(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"PutEvent", "PutEventLater", "PutFacts"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				var (
					mu      sync.Mutex
					said    []string
					refused []uint64
				)
				q := databaseclient.NewQueue(func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
					if m.Number == 1 {
						<-time.After(time.Second) // until the others wait behind it
						panic("a bad write")
					}
					return spec.DatabaseAnswer{}, nil
				}, 10)
				q.Say = func(format string, args ...any) {
					mu.Lock()
					defer mu.Unlock()
					said = append(said, fmt.Sprintf(format, args...))
				}
				q.OnRefused(func(s databaseclient.SetAside) {
					mu.Lock()
					defer mu.Unlock()
					refused = append(refused, s.Message.Number)
				})
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				go q.Run(ctx)
				var sent sync.WaitGroup
				for i, each := range []string{name, name, "PutEvent", "PutEventLater", "PutFacts"} {
					n := uint64(i) + 1
					sent.Go(func() {
						a, err := q.Send(ctx, spec.DatabaseMessage{Name: each, Run: "run", Number: n})
						if err != nil || (a.Refused != nil) != (n == 1) {
							t.Errorf("%s %d: refused %v, %v, want only the first refused", each, n, a.Refused, err)
						}
					})
					synctest.Wait() // it is in the queue
				}
				sent.Wait()
				synctest.Wait()
				mu.Lock()
				defer mu.Unlock()
				if aside := q.SetAside(); q.Waiting() != 0 || len(aside) != 1 || aside[0].Message.Number != 1 || !slices.Equal(refused, []uint64{1}) {
					t.Errorf("%d waiting, set aside %+v, told of %v, want the first write alone", q.Waiting(), aside, refused)
				}
				if len(said) != 1 || !strings.Contains(said[0], "panicked: a bad write") || !strings.Contains(said[0], "queue_test.go") {
					t.Errorf("said %q, want the panic once, with where it was", said)
				}
			})
		})
	}
}
