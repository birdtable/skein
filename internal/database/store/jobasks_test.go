//go:build cgo

package store

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What a run of skein job asks as it starts comes back in a few rows from a
// week of 40,000 runs: a row a job, and the one run that proves its tree,
// in under a kilobyte each, where the week itself is over 10 MB.
//
// What it costs when this fails: each start of a job reads the machine's
// whole week of runs again, and most of the Engine's time goes to it.
func TestAJobStartReadsAFewRowsOfAWeekOfRuns(t *testing.T) {
	t.Parallel()
	w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	const runs, jobs = 40000, 8
	from := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	sqlExec(t, w, `INSERT INTO job_runs (machine, job, slot, started_at, queued_at, ended_at, "exit", project, agent, kind, priority, command, rss_peak, tree, proves)
		SELECT 'box', 'job-' || (i % ?), 0, CAST(? AS TIMESTAMP) + to_seconds(i * 15), CAST(? AS TIMESTAMP) + to_seconds(i * 15), CAST(? AS TIMESTAMP) + to_seconds(i * 15 + 10),
			0, 'acme', 'builder-2', 'builder', 1, ?, i, sha256('tree-' || i), 'full' FROM range(?) t(i)`,
		jobs, from, from, from, strings.Repeat("go test ./internal/... ", 10), runs)
	size := func(v any) int {
		t.Helper()
		b, err := spec.WriteDatabaseValue(v)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	peaks, err := w.JobPeaks(t.Context(), spec.JobPeaksAsk{Machine: "box", Since: from, Runs: 5})
	if err != nil || len(peaks) != jobs || peaks[jobs-1].RSSPeak != runs-1 || size(peaks) > 1<<10 {
		t.Errorf("the peaks: %d rows, %d bytes (%v), want %d rows in under 1 kB: %+v", len(peaks), size(peaks), err, jobs, peaks)
	}
	whole, err := w.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box", Since: from})
	if err != nil || len(whole) != runs || size(whole) < 10<<20 {
		t.Fatalf("the week itself: %d runs, %d bytes (%v)", len(whole), size(whole), err)
	}
	want := whole[runs/2]
	proof, ok, err := w.LastProof(t.Context(), spec.JobProofAsk{Machine: "box", Tier: "full", Tree: want.Tree, Since: from})
	if err != nil || !ok || proof.Key() != want.Key() || size(proof) > 1<<10 {
		t.Errorf("the proving run: %s, %v, %d bytes (%v), want %s in under 1 kB", fmt.Sprint(proof.Key()), ok, size(proof), err, fmt.Sprint(want.Key()))
	}
	suspect, err := w.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box", Since: from, LoadSuspect: true})
	if err != nil || len(suspect) != 0 {
		t.Errorf("the load-suspect runs of a week with none marked: %d (%v)", len(suspect), err)
	}
}
