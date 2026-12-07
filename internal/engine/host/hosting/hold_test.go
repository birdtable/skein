package hosting_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
)

// held is the Host's rows as "agent waits_for HH:MM", oldest first.
func held(t *testing.T, q *heldfake.Queue) []string {
	t.Helper()
	rows, err := q.HeldStarts(context.Background(), "acme", "box")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.Agent+" "+r.WaitsFor+" "+r.Since.Format("15:04"))
	}
	return out
}

func round(t *testing.T, q *heldfake.Queue, minute int, whole bool, starts ...spec.HostWaiting) {
	t.Helper()
	err := hosting.Hold(context.Background(), q, spec.HostRound{Project: "acme", Machine: "box",
		At: time.Date(2026, 12, 7, 12, minute, 0, 0, time.UTC), Whole: whole, Starts: starts})
	if err != nil {
		t.Fatal(err)
	}
}

func waits(agent, on string) spec.HostWaiting {
	return spec.HostWaiting{Agent: agent, WaitsFor: on, Reason: "no " + on}
}

// What it costs when this fails: a start that waits for room is forgotten,
// loses its turn, or stays held after it ran.
func TestAStartWithNoPlaceIsHeldUntilItStarts(t *testing.T) {
	t.Parallel()
	q := &heldfake.Queue{}
	round(t, q, 0, true, waits("builder-2", spec.WaitsForPlace))
	round(t, q, 1, true, waits("builder-2", spec.WaitsForMemory), waits("hub", spec.WaitsForLogin))
	if got, want := held(t, q), []string{"builder-2 memory 12:00", "hub login 12:01"}; !slices.Equal(got, want) {
		t.Fatalf("held %q, want %q", got, want)
	}
	if q.Queue["builder-2"] != spec.QueueHeld {
		t.Errorf("the queue row is %q", q.Queue["builder-2"])
	}
	round(t, q, 2, true, spec.HostWaiting{Agent: "builder-2", Started: true}, waits("hub", spec.WaitsForLogin))
	if got, want := held(t, q), []string{"hub login 12:01"}; !slices.Equal(got, want) {
		t.Errorf("held %q, want %q", got, want)
	}
	if q.Queue["builder-2"] != spec.QueueDone {
		t.Errorf("the queue row is %q", q.Queue["builder-2"])
	}
}

// What it costs when this fails: an agent someone took back is still held,
// or one is dropped because a round could not read it.
func TestAWithdrawnStartIsNoLongerHeld(t *testing.T) {
	t.Parallel()
	q := &heldfake.Queue{}
	round(t, q, 0, true, waits("builder-2", spec.WaitsForPlace))
	round(t, q, 1, false)
	round(t, q, 2, true, spec.HostWaiting{Agent: "builder-2", Reason: "waits for its parent"})
	if got, want := held(t, q), []string{"builder-2 place 12:00"}; !slices.Equal(got, want) {
		t.Fatalf("held %q, want %q", got, want)
	}
	round(t, q, 3, true)
	if got := held(t, q); got != nil {
		t.Errorf("held %q, want none", got)
	}
	if q.Queue["builder-2"] != spec.QueueDone {
		t.Errorf("the queue row is %q", q.Queue["builder-2"])
	}
}

func TestAnEngineThatIsDownIsSaid(t *testing.T) {
	t.Parallel()
	err := hosting.Hold(context.Background(), &heldfake.Queue{Down: spec.ErrEngineDown}, spec.HostRound{Project: "acme"})
	if !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("got %v", err)
	}
}
