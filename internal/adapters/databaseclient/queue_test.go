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
