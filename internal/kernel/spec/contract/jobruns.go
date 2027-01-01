package contract

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// JobHistory checks spec.JobHistory: a run kept at its take has no end, and
// kept again at its release is one row with its end, exit and the load and
// pressure there, and its tree as the release read it again, while what it said at its take stays, its tier among it; the runs come back
// in their key's order (the start, the job, the slot), each machine's
// alone, from Since, of Agent, after After and at most Limit of them where
// asked; a keep with a before drops that machine's older runs and no other
// machine's; and a run the record would not keep is ErrRefusedRow. Its small
// questions are JobAsks'.
func JobHistory(t *testing.T, factory func(*testing.T) spec.JobHistory) {
	t.Helper()
	const box, check, away, checkCommand = "box", "check", "other", "task check"
	h, ctx := factory(t), t.Context()
	at := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	f := func(v float64) *float64 { return &v }
	taken := spec.JobRun{Machine: box, Job: check, Slot: 1, QueuedAt: at.Add(-time.Minute), StartedAt: at, Project: fleet,
		Agent: builder, Kind: "builder", Priority: 1, Command: checkCommand, LoadStart: f(3.5), PressureStart: "normal", Tree: "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", Proves: "full"}
	other := spec.JobRun{Machine: box, Job: "heavy-test", QueuedAt: at.Add(time.Hour), StartedAt: at.Add(time.Hour), Command: "task verify"}
	elsewhere := spec.JobRun{Machine: away, Job: check, QueuedAt: at, StartedAt: at, Agent: builder, Command: checkCommand}
	runs := func(ask spec.JobRunsAsk, want ...spec.JobRun) {
		t.Helper()
		got, err := h.JobRuns(ctx, ask)
		if err != nil || !slices.EqualFunc(got, want, sameJobRun) {
			t.Errorf("%+v: %+v (%v), want %+v", ask, got, err, want)
		}
	}
	keep := func(r spec.JobRun, before time.Time) {
		t.Helper()
		if err := h.KeepJobRun(ctx, r, before); err != nil {
			t.Fatal(err)
		}
	}
	runs(spec.JobRunsAsk{Machine: box})
	keep(other, time.Time{})
	keep(taken, time.Time{})
	keep(elsewhere, time.Time{})
	runs(spec.JobRunsAsk{Machine: box}, taken, other)
	released := taken
	end, exit := at.Add(10*time.Minute), 1
	released.EndedAt, released.Exit, released.LoadEnd, released.PressureEnd, released.Tree = &end, &exit, f(7), "elevated", ""
	rss := int64(1 << 30)
	released.CPUS, released.RSSPeak, released.LoadMax, released.LoadMean, released.LoadSuspect = f(42.5), &rss, f(30), f(20), true
	said := released
	said.Command, said.LoadStart, said.Proves = "something else", f(99), "fast" // what a take said stays
	keep(said, time.Time{})
	runs(spec.JobRunsAsk{Machine: box}, released, other)
	runs(spec.JobRunsAsk{Machine: box, Agent: builder}, released)
	runs(spec.JobRunsAsk{Machine: box, Since: at.Add(time.Minute)}, other)
	runs(spec.JobRunsAsk{Machine: away}, elsewhere)
	beside := spec.JobRun{Machine: box, Job: check, Slot: 2, QueuedAt: at, StartedAt: at, Command: checkCommand}
	keep(beside, time.Time{})
	runs(spec.JobRunsAsk{Machine: box, Limit: 2}, released, beside)
	runs(spec.JobRunsAsk{Machine: box, After: new(released.Key())}, beside, other)
	runs(spec.JobRunsAsk{Machine: box, After: new(beside.Key()), Limit: 1}, other)
	runs(spec.JobRunsAsk{Machine: box, After: new(other.Key())})
	runs(spec.JobRunsAsk{Machine: box, Agent: builder, After: new(released.Key())})
	keep(other, at.Add(time.Minute))
	runs(spec.JobRunsAsk{Machine: box}, other)
	runs(spec.JobRunsAsk{Machine: away}, elsewhere)
	for _, bad := range []spec.JobRun{
		{Job: check, QueuedAt: at, StartedAt: at},
		{Machine: box, QueuedAt: at, StartedAt: at},
		{Machine: box, Job: check, StartedAt: at},
		{Machine: box, Job: check, QueuedAt: at.Add(time.Second), StartedAt: at},
		{Machine: box, Job: check, Slot: -1, QueuedAt: at, StartedAt: at},
		{Machine: box, Job: check, QueuedAt: at, StartedAt: at, EndedAt: &end},
		{Machine: box, Job: check, QueuedAt: at, StartedAt: at, EndedAt: &at, Exit: &exit, LoadEnd: f(-1)},
		{Machine: box, Job: check, QueuedAt: at, StartedAt: end, EndedAt: &at, Exit: &exit},
	} {
		if err := h.KeepJobRun(ctx, bad, time.Time{}); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("run %+v: %v, want ErrRefusedRow", bad, err)
		}
	}
	runs(spec.JobRunsAsk{Machine: box}, other)
	JobAsks(t, factory)
}

func sameJobRun(a, b spec.JobRun) bool {
	sameTime := func(x, y *time.Time) bool { return (x == nil) == (y == nil) && (x == nil || x.Equal(*y)) }
	sameInt := func(x, y *int) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	sameFloat := func(x, y *float64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.Machine == b.Machine && a.Job == b.Job && a.Slot == b.Slot && a.StartedAt.Equal(b.StartedAt) &&
		a.QueuedAt.Equal(b.QueuedAt) && sameTime(a.EndedAt, b.EndedAt) && sameInt(a.Exit, b.Exit) &&
		a.Project == b.Project && a.Agent == b.Agent && a.Kind == b.Kind && a.Priority == b.Priority && a.Command == b.Command &&
		sameFloat(a.LoadStart, b.LoadStart) && sameFloat(a.LoadEnd, b.LoadEnd) &&
		a.PressureStart == b.PressureStart && a.PressureEnd == b.PressureEnd &&
		sameFloat(a.CPUS, b.CPUS) && sameFloat(a.LoadMax, b.LoadMax) && sameFloat(a.LoadMean, b.LoadMean) &&
		(a.RSSPeak == nil) == (b.RSSPeak == nil) && (a.RSSPeak == nil || *a.RSSPeak == *b.RSSPeak) && a.LoadSuspect == b.LoadSuspect &&
		sameProof(a, b)
}

// sameProof is whether a and b ran on the same tree and prove the same tier.
func sameProof(a, b spec.JobRun) bool { return a.Tree == b.Tree && a.Proves == b.Proves }

// KeepJobRun is spec.JobHistory's.
func (k *Kept) KeepJobRun(_ context.Context, r spec.JobRun, before time.Time) error {
	if k.Down != nil {
		return k.Down
	}
	if err := r.Check(); err != nil {
		return err
	}
	i := slices.IndexFunc(k.jobRuns, func(o spec.JobRun) bool {
		return o.Machine == r.Machine && o.Job == r.Job && o.Slot == r.Slot && o.StartedAt.Equal(r.StartedAt)
	})
	if i < 0 {
		k.jobRuns = append(k.jobRuns, r)
	} else {
		o := &k.jobRuns[i]
		o.EndedAt, o.Exit, o.LoadEnd, o.PressureEnd, o.Tree = r.EndedAt, r.Exit, r.LoadEnd, r.PressureEnd, r.Tree
		o.CPUS, o.RSSPeak, o.LoadMax, o.LoadMean, o.LoadSuspect = r.CPUS, r.RSSPeak, r.LoadMax, r.LoadMean, r.LoadSuspect
	}
	if !before.IsZero() {
		k.jobRuns = slices.DeleteFunc(k.jobRuns, func(o spec.JobRun) bool { return o.Machine == r.Machine && o.StartedAt.Before(before) })
	}
	return nil
}

// JobRuns is spec.JobHistory's.
func (k *Kept) JobRuns(_ context.Context, ask spec.JobRunsAsk) ([]spec.JobRun, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	out := k.runsIn(ask.Asks)
	if ask.Limit > 0 && len(out) > ask.Limit {
		out = out[:ask.Limit]
	}
	return out, nil
}

// runsIn is the runs of k that asks names, in their key's order.
func (k *Kept) runsIn(asks func(spec.JobRun) bool) []spec.JobRun {
	out := slices.DeleteFunc(slices.Clone(k.jobRuns), func(r spec.JobRun) bool { return !asks(r) })
	slices.SortFunc(out, func(a, b spec.JobRun) int { return a.Key().Compare(b.Key()) })
	return out
}

// JobPeaks is spec.JobHistory's.
func (k *Kept) JobPeaks(_ context.Context, ask spec.JobPeaksAsk) ([]spec.JobPeak, error) {
	if k.Down != nil {
		return nil, k.Down
	}
	return peaksOf(k.runsIn(spec.JobRunsAsk{Machine: ask.Machine, Since: ask.Since}.Asks), ask.Runs), nil
}

// LastProof is spec.JobHistory's.
func (k *Kept) LastProof(_ context.Context, ask spec.JobProofAsk) (spec.JobRun, bool, error) {
	if k.Down != nil {
		return spec.JobRun{}, false, k.Down
	}
	r, ok := proofOf(k.runsIn(spec.JobRunsAsk{Machine: ask.Machine, Since: ask.Since}.Asks), ask)
	return r, ok, nil
}
