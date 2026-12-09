package edges

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type sumsRead struct{ err error }

func (s sumsRead) MachineEventSums(context.Context, string, time.Time, time.Time) ([]spec.EventSum, error) {
	return []spec.EventSum{{}}, s.err
}

// What it costs when this fails: doctor's read of the sums leaves no record,
// or its failure is lost.
func TestTheMachineEventSumsWrapperCarriesTheRead(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(event.Event) error { events++; return nil }}
	for _, want := range []error{nil, spec.ErrEngineDown} {
		sums, err := WrapMachineEventSums(sumsRead{err: want}, rec, EngineDoorLink())
		if err != nil {
			t.Fatal(err)
		}
		got, err := sums.MachineEventSums(context.Background(), "edge.", time.Unix(1, 0), time.Unix(2, 0))
		if len(got) != 1 || !errors.Is(err, want) {
			t.Errorf("got %+v, %v, want %v", got, err, want)
		}
	}
	if events != 2 {
		t.Errorf("%d events, want one a read", events)
	}
}
