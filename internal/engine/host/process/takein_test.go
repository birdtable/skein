package process

import (
	"context"
	"slices"
	"testing"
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
