package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineRuns checks spec.EngineRuns: a run is kept with no stop until one
// is put, a stop put again over it keeps one row with its first starter, a
// stop of a run never put makes its row, the runs come back the oldest
// first and each machine's alone, and a run the record would not keep is
// ErrRefusedRow.
func EngineRuns(t *testing.T, factory func(*testing.T) spec.EngineRuns) {
	t.Helper()
	const box = "box"
	r, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	first := spec.EngineRun{Machine: box, StartedAt: at, StartedBy: spec.EngineStartedByService, LastSeenAt: at}
	second := spec.EngineRun{Machine: box, StartedAt: at.Add(time.Hour), StartedBy: spec.EngineStartedByHand, LastSeenAt: at.Add(time.Hour)}
	away := spec.EngineRun{Machine: "other", StartedAt: at, StartedBy: spec.EngineStartedByHand, LastSeenAt: at}
	runs := func(machine string, want ...spec.EngineRun) {
		t.Helper()
		got, err := r.RunsOfEngine(ctx, machine)
		if err != nil || !slices.EqualFunc(got, want, sameRun) {
			t.Errorf("%s ran %+v (%v), want %+v", machine, got, err, want)
		}
	}
	put := func(run spec.EngineRun) {
		t.Helper()
		if err := r.PutEngineRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	runs(box)
	put(second)
	put(first)
	put(away)
	runs(box, first, second)
	first.LastSeenAt = at.Add(time.Minute)
	put(first)
	runs(box, first, second)
	stopped := second
	stopped.LastSeenAt, stopped.StoppedAt, stopped.StopReason = at.Add(2*time.Hour), at.Add(2*time.Hour), spec.EngineStopCommand
	again := stopped
	again.StartedBy = spec.EngineStartedByService
	put(again)
	stopped.StartedBy = spec.EngineStartedByHand
	late := spec.EngineRun{Machine: box, StartedAt: at.Add(3 * time.Hour), StartedBy: spec.EngineStartedByHand,
		LastSeenAt: at.Add(4 * time.Hour), StoppedAt: at.Add(4 * time.Hour), StopReason: spec.EngineStopSignal}
	put(late)
	runs(box, first, stopped, late)
	rested := spec.EngineRun{Machine: "rests", StartedAt: at, StartedBy: spec.EngineStartedByHand,
		LastSeenAt: at.Add(time.Hour), StoppedAt: at.Add(time.Hour), StopReason: spec.EngineStopRested}
	put(rested)
	runs("rests", rested)
	runs("other", away)
	for _, bad := range []spec.EngineRun{
		{Machine: box, LastSeenAt: at, StartedBy: spec.EngineStartedByHand},
		{Machine: box, StartedAt: at, StartedBy: spec.EngineStartedByHand},
		{Machine: box, StartedAt: at, LastSeenAt: at, StartedBy: "cron"},
		{Machine: box, StartedAt: at, LastSeenAt: at, StartedBy: spec.EngineStartedByHand, StoppedAt: at},
		{Machine: box, StartedAt: at, LastSeenAt: at, StartedBy: spec.EngineStartedByHand, StoppedAt: at, StopReason: "bored"},
	} {
		if err := r.PutEngineRun(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("run %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	runs(box, first, stopped, late)
}

func sameRun(a, b spec.EngineRun) bool {
	return a.Machine == b.Machine && a.StartedAt.Equal(b.StartedAt) && a.StartedBy == b.StartedBy &&
		a.LastSeenAt.Equal(b.LastSeenAt) &&
		a.StoppedAt.Equal(b.StoppedAt) && a.StopReason == b.StopReason
}

// PutEngineRun is spec.EngineRuns'.
func (k *Kept) PutEngineRun(_ context.Context, r spec.EngineRun) error {
	if k.Down != nil {
		return k.Down
	}
	if err := r.Check(); err != nil {
		return err
	}
	i := slices.IndexFunc(k.runs, func(o spec.EngineRun) bool { return o.Machine == r.Machine && o.StartedAt.Equal(r.StartedAt) })
	if i < 0 {
		k.runs = append(k.runs, r)
		return nil
	}
	k.runs[i].LastSeenAt, k.runs[i].StoppedAt, k.runs[i].StopReason = r.LastSeenAt, r.StoppedAt, r.StopReason
	return nil
}

// RunsOfEngine is spec.EngineRuns'.
func (k *Kept) RunsOfEngine(_ context.Context, machine string) ([]spec.EngineRun, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	out := slices.DeleteFunc(slices.Clone(k.runs), func(r spec.EngineRun) bool { return r.Machine != machine })
	slices.SortFunc(out, func(a, b spec.EngineRun) int { return a.StartedAt.Compare(b.StartedAt) })
	return out, nil
}
