//go:build cgo

package store

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fleetWriter is the one writer of acme's database, with the record's live
// tables; closed with the test.
func fleetWriter(t *testing.T) *Writer {
	t.Helper()
	w, err := OpenFleetWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

// t0 is the time the tests' rows are written about.
const t0s = "2026-12-07T06:00:00Z"

func at0(t *testing.T) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, t0s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A fleet's Orchestrator is one row: none until one is recorded, then the
// one recorded last, read back as it was written; a place the record does
// not know is refused and leaves the row as it was.
//
// What it costs when this fails: an Orchestrator that starts again reads a
// fleet as orchestrated by no one, or by a place half written.
func TestAFleetRecordsTheOneOrchestratorItHas(t *testing.T) {
	t.Parallel()
	t0 := at0(t)
	w := fleetWriter(t)
	ctx := t.Context()
	if _, ok, err := w.Orchestrator(ctx, "acme"); err != nil || ok {
		t.Fatalf("a new fleet's orchestrator: %v %v, want none", ok, err)
	}
	here := spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box", Since: t0, Protocol: 1}
	if err := w.PutOrchestrator(ctx, here); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := w.Orchestrator(ctx, "acme"); err != nil || !ok || got != here {
		t.Errorf("read back %+v %v %v, want %+v", got, ok, err, here)
	}
	moved := spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box-2", Since: t0.Add(time.Hour), HandedFrom: "box", Protocol: 1}
	if err := w.PutOrchestrator(ctx, moved); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := w.Orchestrator(ctx, "acme"); got != moved {
		t.Errorf("after a hand-over read %+v, want %+v", got, moved)
	}
	if err := w.PutOrchestrator(ctx, spec.Orchestrator{Project: "acme", Place: "cloud", Since: t0, Protocol: 1}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a place that is neither machine nor server answered %v, want the record's refusal", err)
	}
	if err := w.PutOrchestrator(ctx, spec.Orchestrator{Place: spec.PlaceMachine, Since: t0, Protocol: 1}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("an orchestrator of no fleet answered %v, want the record's refusal", err)
	}
	if got, _, _ := w.Orchestrator(ctx, "acme"); got != moved {
		t.Errorf("a refused write left %+v, want %+v", got, moved)
	}
	if _, ok, _ := w.Orchestrator(ctx, "tidy"); ok {
		t.Error("tidy read acme's orchestrator")
	}
}

// The queue is read back as what is not done, in its order, each row as
// written over last, with an empty work item, machine and earliest time
// read as none; another fleet's rows are not in it.
//
// What it costs when this fails: an Orchestrator that starts again does a
// finished start twice, or out of turn.
func TestTheQueueReadsBackWhatIsNotDoneInOrder(t *testing.T) {
	t.Parallel()
	t0 := at0(t)
	w := fleetWriter(t)
	ctx := t.Context()
	put := func(q spec.Queued) {
		t.Helper()
		if err := w.PutQueued(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	start := spec.Queued{Project: "acme", Seq: 3, Action: "start", Agent: "builder-2", WorkItem: "acme-12", Machine: "box",
		NotBefore: t0.Add(time.Minute), State: "waiting", CreatedAt: t0}
	wake := spec.Queued{Project: "acme", Seq: 1, Action: "wake", Agent: "hub", State: "sent", Attempts: 1, CreatedAt: t0}
	put(start)
	put(wake)
	put(spec.Queued{Project: "acme", Seq: 2, Action: "park", Agent: "hub", State: "done", CreatedAt: t0})
	put(spec.Queued{Project: "tidy", Seq: 0, Action: "start", Agent: "hub", State: "waiting", CreatedAt: t0})
	wake.Attempts = 2
	put(wake)
	got, err := w.Queued(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != wake || got[1] != start {
		t.Errorf("acme's queue read %+v, want the wake then the start, the done park left out", got)
	}
	if err := w.PutQueued(ctx, spec.Queued{Project: "acme", Seq: 4, Action: "fly", Agent: "hub", State: "waiting", CreatedAt: t0}); err == nil {
		t.Error("an action the queue does not know was queued")
	}
}

// A timer is read back as set, the next to fire first: one that fires once
// has no repeat, one not fired yet no last time, and setting a timer again
// replaces it.
//
// What it costs when this fails: a fleet's timer fires again and again when
// it was set to fire once, or never fires.
func TestTimersReadBackAsSetTheNextFirst(t *testing.T) {
	t.Parallel()
	t0 := at0(t)
	w := fleetWriter(t)
	ctx := t.Context()
	once := spec.Timer{Project: "acme", Name: "wake hub", FiresAt: t0.Add(2 * time.Hour), Action: "wake", Agent: "hub"}
	every := spec.Timer{Project: "acme", Name: "report", Every: 90 * time.Minute, FiresAt: t0.Add(time.Hour), Action: "report",
		LastFiredAt: t0.Add(-30 * time.Minute)}
	for _, tm := range []spec.Timer{once, every, {Project: "tidy", Name: "report", FiresAt: t0, Action: "report"}} {
		if err := w.PutTimer(ctx, tm); err != nil {
			t.Fatal(err)
		}
	}
	got, err := w.Timers(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != every || got[1] != once {
		t.Errorf("acme's timers read %+v, want the report then the wake", got)
	}
	once.FiresAt = t0
	if err := w.PutTimer(ctx, once); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.Timers(ctx, "acme"); len(got) != 2 || got[0] != once {
		t.Errorf("after the wake was set sooner read %+v, want it first", got)
	}
	if err := w.PutTimer(ctx, spec.Timer{Project: "acme", Name: "x", Every: -time.Second, FiresAt: t0, Action: "wake"}); err == nil {
		t.Error("a timer repeating every -1s was set")
	}
}

// Rows put at once from many goroutines all land, through the one writer.
//
// What it costs when this fails: two parts of the Orchestrator queueing at
// once lose one of the two.
func TestRowsPutAtOnceAllLand(t *testing.T) {
	t.Parallel()
	t0 := at0(t)
	w := fleetWriter(t)
	ctx := t.Context()
	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for i := range n {
		wg.Go(func() {
			errs <- w.PutQueued(ctx, spec.Queued{Project: "acme", Seq: int64(i + 1), Action: "start", Agent: "hub", State: "waiting", CreatedAt: t0})
		})
		wg.Go(func() { // the same row each time: one survives, none fails
			errs <- w.PutTimer(ctx, spec.Timer{Project: "acme", Name: "report", FiresAt: t0.Add(time.Duration(i) * time.Minute), Action: "report"})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if got, _ := w.Queued(ctx, "acme"); len(got) != n {
		t.Errorf("%d rows were queued at once and %d read back", n, len(got))
	}
	if got, _ := w.Timers(ctx, "acme"); len(got) != 1 {
		t.Errorf("one timer set %d times at once read back as %d", n, len(got))
	}
}
