package engineclient

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

func (k *rowsKeeper) Keeping() []spec.Keeping                { return nil }
func (k *rowsKeeper) Jobs() spec.EngineJobs                  { return spec.EngineJobs{Contract: spec.DoorVersion} }
func (k *rowsKeeper) ProjectRows() (spec.ProjectRows, error) { return k, nil }

func (k *rowsKeeper) JobHistory() (spec.JobHistory, error) { return k, nil }

// The client over the socket keeps the job history's contract the
// machine's database keeps, so a run is not lost or changed on the way,
// and a socket nothing listens on is ErrEngineDown on each of its calls.
//
// What it costs when this fails: skein job history says a landing waited
// or ran for a time it did not, or misses the run.
func TestTheClientKeepsTheJobHistoryContract(t *testing.T) {
	t.Parallel()
	kepttest.JobHistory(t, func(t *testing.T) spec.JobHistory {
		t.Helper()
		return keptClient(t)
	})
	down := AtSocket(testkit.ShortDir(t))
	at := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	_, read := down.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
	_, peaks := down.JobPeaks(t.Context(), spec.JobPeaksAsk{Machine: "box", Runs: 5})
	_, _, proof := down.LastProof(t.Context(), spec.JobProofAsk{Machine: "box", Tier: "full", Tree: "d94de7d"})
	for call, err := range map[string]error{
		"KeepJobRun": down.KeepJobRun(t.Context(), spec.JobRun{Machine: "box", Job: "check", QueuedAt: at, StartedAt: at}, time.Time{}),
		"JobRuns":    read,
		"JobPeaks":   peaks,
		"LastProof":  proof,
	} {
		if !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s with nothing listening: %v, want ErrEngineDown", call, err)
		}
	}
}

// A machine's job history longer than one answer may hold comes back whole,
// the oldest first, a page at a time, and a read of every run at one start
// time, told apart by job and slot alone, loses none at a page's edge.
//
// What it costs when this fails: skein job history over more than a day of
// runs ends with "unexpected EOF", and the run history that no install
// wipes cannot be read.
func TestTheClientReadsAJobHistoryPastOneAnswer(t *testing.T) {
	t.Parallel()
	c := keptClient(t)
	at := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	command := strings.Repeat("go test ./internal/... ", 20)
	var want []spec.JobRun
	for i := range 3000 {
		start := at.Add(time.Duration(i/4) * time.Minute) // four runs a start: two jobs, two slots
		r := spec.JobRun{Machine: "box", Job: []string{"check", "heavy-test"}[i%2], Slot: i / 2 % 2,
			QueuedAt: start, StartedAt: start, Command: command}
		if err := c.KeepJobRun(t.Context(), r, time.Time{}); err != nil {
			t.Fatal(err)
		}
		want = append(want, r)
	}
	slices.SortStableFunc(want, func(a, b spec.JobRun) int { return a.Key().Compare(b.Key()) })
	got, err := c.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
	if err != nil {
		t.Fatalf("read %d runs: %v", len(want), err)
	}
	if len(got) != len(want) {
		t.Fatalf("read %d runs, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Key() != want[i].Key() {
			t.Fatalf("run %d is %+v, want %+v", i, got[i].Key(), want[i].Key())
		}
	}
	some, err := c.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box", Limit: 5, After: new(want[9].Key())})
	if err != nil || len(some) != 5 || some[0].Key() != want[10].Key() || some[4].Key() != want[14].Key() {
		t.Errorf("five runs after the tenth: %+v (%v), want the 11th to the 15th", some, err)
	}
}
