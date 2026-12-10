package engineclient

import (
	"errors"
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
	for call, err := range map[string]error{
		"KeepJobRun": down.KeepJobRun(t.Context(), spec.JobRun{Machine: "box", Job: "check", QueuedAt: at, StartedAt: at}, time.Time{}),
		"JobRuns":    read,
	} {
		if !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s with nothing listening: %v, want ErrEngineDown", call, err)
		}
	}
}
