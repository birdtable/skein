package process

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The Engine's job history drops, at each write, the runs started longer
// ago than the machine keeps, read at the write; and an engine with no
// machine's database refuses it.
//
// What it costs when this fails: the machine's database grows with every
// job run for good, or drops runs a person asked to keep.
func TestTheJobHistoryKeepsWhatTheMachineSays(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	keep := 24 * time.Hour
	fl := NewFleets(func() time.Time { return now })
	if _, err := fl.JobHistory(); err == nil {
		t.Error("an engine with no machine's database kept a job history")
	}
	kept := &keptMachine{}
	fl.machine, fl.jobKeep = kept, func() time.Duration { return keep }
	h, err := fl.JobHistory()
	if err != nil {
		t.Fatal(err)
	}
	run := func(at time.Time) spec.JobRun {
		return spec.JobRun{Machine: "box", Job: "check", QueuedAt: at, StartedAt: at, Command: "task check"}
	}
	for _, at := range []time.Time{now.Add(-3 * 24 * time.Hour), now.Add(-time.Hour), now} {
		if err := h.KeepJobRun(t.Context(), run(at), time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := h.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"}); len(got) != 2 {
		t.Errorf("kept %d runs, want the 2 of the last day", len(got))
	}
	keep = time.Minute
	if err := h.KeepJobRun(t.Context(), run(now), time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"}); len(got) != 1 {
		t.Errorf("kept %d runs after the keep fell to a minute, want 1", len(got))
	}
}

// keptMachine is a machine's database that keeps only its job history.
type keptMachine struct{ contract.Kept }

func (*keptMachine) Close() error { return nil }
