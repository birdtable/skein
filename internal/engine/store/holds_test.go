//go:build cgo

package store

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet keeps why each agent is held down: a person's stop, an idle
// stand-down and a park, each read back whole. A park or a stand-down
// leaves a person's stop as it is, a later one replaces the earlier, and a
// release takes out a person's stops, the named agents' holds or only
// what wakes, returning who it released, sorted.
//
// What it costs when this fails: a note wakes an agent a person stopped, or
// up --apply starts an agent the watch put to sleep.
func TestAFleetKeepsWhatHoldsAnAgentDown(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	hold := func(agent, by, reason string) spec.StopHold {
		return spec.StopHold{Project: "acme", Agent: agent, By: by, At: at, Reason: reason}
	}
	stop, asleep := hold("hub", "stop", ""), hold("builder-1", "skein", "asleep")
	asleep.For = "idle_timeout"
	if err := w.PutHolds(ctx, []spec.StopHold{stop, asleep}, true); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Holds(ctx, "acme"); err != nil || !slices.Equal(got, []spec.StopHold{asleep, stop}) {
		t.Fatalf("holds read %+v %v, want %+v", got, err, []spec.StopHold{asleep, stop})
	}
	if got, err := w.Holds(ctx, "shop"); err != nil || len(got) != 0 {
		t.Errorf("another fleet's holds read %+v %v, want none", got, err)
	}

	if err := w.PutHolds(ctx, []spec.StopHold{hold("hub", "park", "parked")}, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.Holds(ctx, "acme"); got[1] != stop {
		t.Errorf("a park replaced a person's stop: %+v", got[1])
	}
	later := hold("builder-1", "park", "parked")
	if err := w.PutHolds(ctx, []spec.StopHold{later}, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.Holds(ctx, "acme"); got[0] != later {
		t.Errorf("a park did not replace a stand-down: %+v", got[0])
	}
	if err := w.PutHolds(ctx, []spec.StopHold{hold("hub", "stop --all", "")}, true); err != nil {
		t.Fatal(err)
	}
	if err := w.PutHolds(ctx, []spec.StopHold{{Project: "acme", Agent: "hub", At: at}}, false); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a hold with no holder: %v, want refused", err)
	}

	if out, err := w.ReleaseHolds(ctx, "acme", []string{"hub"}, spec.ReleaseWaking); err != nil || len(out) != 0 {
		t.Errorf("waking release of a stop took out %v %v, want none", out, err)
	}
	if out, err := w.ReleaseHolds(ctx, "acme", nil, spec.ReleasePersons); err != nil || !slices.Equal(out, []string{"hub"}) {
		t.Errorf("persons release took out %v %v, want hub", out, err)
	}
	if out, err := w.ReleaseHolds(ctx, "acme", []string{"builder-1", "nobody"}, spec.ReleaseNamed); err != nil || !slices.Equal(out, []string{"builder-1"}) {
		t.Errorf("named release took out %v %v, want builder-1", out, err)
	}
	if _, err := w.ReleaseHolds(ctx, "acme", nil, "all"); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("an unknown scope: %v, want refused", err)
	}
}

// Stops at once each keep their hold: the fleet's one writer commits each
// in turn, so none writes over another's agent, a park's and a release's
// among them.
//
// What it costs when this fails: two people stop two agents at once, one
// hold is lost, and a round starts again an agent a person just stopped.
func TestStopsAtOnceKeepEveryHold(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	put := func(agent, by, reason string) error {
		return w.PutHolds(ctx, []spec.StopHold{{Project: "acme", Agent: agent, By: by, At: at, Reason: reason}}, reason == "")
	}
	if err := put("gone", "stop", ""); err != nil {
		t.Fatal(err)
	}
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n+2)
	for i := range n {
		wg.Go(func() { errs <- put(fmt.Sprintf("builder-%d", i), "stop", "") })
	}
	wg.Go(func() { errs <- put("parked", "park", "parked") })
	wg.Go(func() {
		_, err := w.ReleaseHolds(ctx, "acme", []string{"gone"}, spec.ReleaseNamed)
		errs <- err
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Holds(ctx, "acme")
	if err != nil || len(got) != n+1 {
		t.Fatalf("%d holds %v, want %d with gone released", len(got), err, n+1)
	}
	for _, h := range got {
		if h.Agent == "gone" {
			t.Error("the release was lost: gone is held")
		}
	}
}
