package databaseclient_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"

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
	if _, err := write(gone, 4); !errors.Is(err, databaseclient.ErrQueueFull) {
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
