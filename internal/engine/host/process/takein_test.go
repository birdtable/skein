package process

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// starved is a fleet's database whose intake never gets a turn, as a busy
// writer's does not: a later put waits until its caller stops waiting.
type starved struct {
	decided
	put []string
}

func (s *starved) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	s.put = append(s.put, e.ID)
	return nil
}

func (*starved) PutEventLater(ctx context.Context, _ spec.SpoolEvent, _ []byte) error {
	<-ctx.Done()
	return ctx.Err()
}

// A take-in a call waits on writes each event as a request, not behind the
// requests on the intake.
//
// What it costs when this fails: a binding read waits out the take-in's two
// seconds whenever an event is unsent and the writer is busy.
func TestATakeInACallWaitsOnIsNotWrittenOnTheIntake(t *testing.T) {
	t.Parallel()
	db := &starved{decided: acmeDB()}
	fl := NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	fl.has = func(string) (bool, error) { return true, nil }
	var failed error
	fl.takeFleet = func(fleet string, put func(spec.SpoolEvent, []byte) error) error {
		failed = put(spec.SpoolEvent{ID: "e1", Project: fleet}, nil)
		return failed
	}
	fl.TakeIn(t.Context(), "acme")
	if failed != nil || !slices.Equal(db.put, []string{"e1"}) {
		t.Errorf("took in %v, %v, want e1 written as a request", db.put, failed)
	}
}

// counting is a fleet's database that counts the events put into it, each
// taking a while.
type counting struct {
	decided
	puts atomic.Int64
}

func (c *counting) PutEventLater(context.Context, spec.SpoolEvent, []byte) error {
	c.puts.Add(1)
	<-time.After(time.Millisecond)
	return nil
}

// An event two take-ins read at once, the one its file's notice starts and
// the one the hook call that left it starts, is written once, and both know
// how it went. One read again later is written again: its file is still there.
//
// What it costs when this fails: every tool call is stored twice, two messages
// and two commits for each of its events.
func TestAnEventTwoTakeInsReadAtOnceIsWrittenOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		db := &counting{decided: acmeDB()}
		fl := NewFleets(time.Now)
		fl.open = func(string) (FleetDatabase, error) { return db, nil }
		fl.has = func(string) (bool, error) { return true, nil }
		for pass := range int64(2) {
			took := make(chan error, 2)
			for range 2 {
				go func() { took <- fl.putUnsent(t.Context(), spec.SpoolEvent{ID: "e1", Project: "acme"}, nil, true) }()
			}
			for range 2 {
				if err := <-took; err != nil {
					t.Error(err)
				}
			}
			if n := db.puts.Load(); n != pass+1 {
				t.Errorf("pass %d: %d writes, want %d", pass+1, n, pass+1)
			}
		}
	})
}
