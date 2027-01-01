package contract

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// askMachines, askCommands and askTiers are the made-up history's, the last
// of each one the history has no run of.
func askMachines() []string { return []string{"acme-1", "acme-2", "acme-3"} }
func askCommands() []string { return []string{"task one", "task two", "task three"} }
func askTiers() []string    { return []string{"stop", "whole", "", "fast"} }

// askTree is the i-th run's tree, one of three.
func askTree(i int) string {
	return fmt.Sprintf("%da94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d", i%3)
}

// JobAsks checks the questions spec.JobHistory answers of a history it does
// not hand over: each answer is the one a walk over the whole history gives,
// which is how skein job read them before the database was asked. The history
// has runs with no peak read, jobs with fewer runs than are asked of, two
// slots at one start, red and unended runs, and a second machine's runs in
// the same table.
func JobAsks(t *testing.T, factory func(*testing.T) spec.JobHistory) {
	t.Helper()
	h, at := factory(t), time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	for i := range 120 {
		if err := h.KeepJobRun(t.Context(), askedRun(at, i), time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	proofs, none := 0, 0
	for _, machine := range askMachines() {
		for _, since := range []time.Time{{}, at.Add(12 * time.Minute), at.Add(27 * time.Minute), at.Add(time.Hour)} {
			whole, err := h.JobRuns(t.Context(), spec.JobRunsAsk{Machine: machine, Since: since})
			if err != nil {
				t.Fatal(err)
			}
			smallAsks(t, h, machine, since, whole)
			proven, asked := proofAsks(t, h, machine, since, whole)
			proofs, none = proofs+proven, none+asked-proven
		}
	}
	if proofs == 0 || none == 0 {
		t.Errorf("%d asks were proven and %d were not: the history asks nothing of one of them", proofs, none)
	}
}

// askedRun is the i-th run of the made-up history, which starts at.
func askedRun(at time.Time, i int) spec.JobRun {
	start := at.Add(time.Duration(i/4) * time.Minute)
	r := spec.JobRun{Machine: askMachines()[i%4/3], Job: []string{"tests", "lint", "tests"}[i%3], Slot: i % 4,
		QueuedAt: start, StartedAt: start, Agent: builder, Command: askCommands()[i%5%2]}
	if i == 50 || i == 52 { // two runs, fewer than are asked of
		r.Job = "rare"
	}
	if i%7 == 0 { // never ended
		return r
	}
	end, exit := start.Add(time.Minute), i%11%3/2
	r.EndedAt, r.Exit, r.LoadSuspect = &end, &exit, exit != 0 && i%2 == 0
	r.Tree, r.Proves = askTree(i/2), askTiers()[i%13%3]
	if i%5 != 0 && i < 100 { // the latest runs of all have none read
		r.RSSPeak = new(int64(i*7919%101) << 20)
	}
	return r
}

// smallAsks holds machine's peaks and its runs slow for load alone to a walk
// over whole, its runs since.
func smallAsks(t *testing.T, h spec.JobHistory, machine string, since time.Time, whole []spec.JobRun) {
	t.Helper()
	for _, runs := range []int{1, 5, 1000} {
		ask := spec.JobPeaksAsk{Machine: machine, Since: since, Runs: runs}
		if got, err := h.JobPeaks(t.Context(), ask); err != nil || !slices.Equal(got, peaksOf(whole, runs)) {
			t.Errorf("%+v: %+v (%v), want %+v", ask, got, err, peaksOf(whole, runs))
		}
	}
	ask := spec.JobRunsAsk{Machine: machine, Since: since, LoadSuspect: true}
	want := slices.DeleteFunc(slices.Clone(whole), func(r spec.JobRun) bool { return !r.LoadSuspect })
	if got, err := h.JobRuns(t.Context(), ask); err != nil || !slices.EqualFunc(got, want, sameJobRun) {
		t.Errorf("%+v: %+v (%v), want %+v", ask, got, err, want)
	}
}

// proofAsks holds the run that proves each tier, tree and command on machine
// to a walk over whole, its runs since, and is how many were proven of how
// many asked.
func proofAsks(t *testing.T, h spec.JobHistory, machine string, since time.Time, whole []spec.JobRun) (proven, asked int) {
	t.Helper()
	for _, tier := range askTiers() {
		for _, tree := range []string{askTree(0), askTree(1)[:7], askTree(1)[:6], "", "%a94de7", "ffffffff"} {
			for _, command := range append([]string{""}, askCommands()...) {
				ask := spec.JobProofAsk{Machine: machine, Tier: tier, Tree: tree, Command: command, Since: since}
				want, found := proofOf(whole, ask)
				got, ok, err := h.LastProof(t.Context(), ask)
				if err != nil || ok != found || !sameJobRun(got, want) {
					t.Errorf("%+v: %+v %v (%v), want %+v %v", ask, got, ok, err, want, found)
				}
				asked++
				if found {
					proven++
				}
			}
		}
	}
	return proven, asked
}

// peaksOf is spec.JobHistory's JobPeaks by a walk over history, oldest first:
// the most memory each job's last runs runs with a peak used.
func peaksOf(history []spec.JobRun, runs int) []spec.JobPeak {
	peaks, seen := map[string]int64{}, map[string]int{}
	for _, r := range slices.Backward(history) {
		if r.RSSPeak == nil || seen[r.Job] == runs {
			continue
		}
		seen[r.Job]++
		peaks[r.Job] = max(peaks[r.Job], *r.RSSPeak)
	}
	var out []spec.JobPeak
	for _, job := range slices.Sorted(maps.Keys(peaks)) {
		out = append(out, spec.JobPeak{Job: job, RSSPeak: peaks[job]})
	}
	return out
}

// proofOf is spec.JobHistory's LastProof by a walk over history, oldest first.
func proofOf(history []spec.JobRun, ask spec.JobProofAsk) (spec.JobRun, bool) {
	for _, r := range slices.Backward(history) {
		if ask.Asks(r) {
			return r, true
		}
	}
	return spec.JobRun{}, false
}
