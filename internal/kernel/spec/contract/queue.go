package contract

// The QueueRows slot's suite: a fleet's queue as its Orchestrator writes
// it, one open row an agent's action, ended done.

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// QueueRows checks spec.QueueRows: a row put with no seq takes the fleet's
// next and reads back in seq order; put again for its agent's action it is
// written over in place, its seq and when it was made kept; a row put done
// leaves the open rows, and a done put where none is open writes nothing
// and is no error; one fleet's queue is not another's.
func QueueRows(t *testing.T, factory func(*testing.T) spec.QueueRows) {
	t.Helper()
	hold(t, factory, []promise[spec.QueueRows]{
		{"a row with no seq takes the next, in seq order", func(t *testing.T, q spec.QueueRows) {
			t.Helper()
			putQueued(t, q, waiting(builder, queuedAt), waiting(hub, queuedAt.Add(time.Minute)))
			opens(t, q, fleet, []int64{1, 2}, []string{builder, hub})
		}},
		{"an agent's open row is written over in place", func(t *testing.T, q spec.QueueRows) {
			t.Helper()
			putQueued(t, q, waiting(builder, queuedAt), waiting(hub, queuedAt))
			later := waiting(builder, queuedAt.Add(time.Hour))
			later.NotBefore = queuedAt.Add(2 * time.Hour)
			putQueued(t, q, later)
			got := opens(t, q, fleet, []int64{1, 2}, []string{builder, hub})
			if len(got) == 2 && (!got[0].CreatedAt.Equal(queuedAt) || !got[0].NotBefore.Equal(later.NotBefore)) {
				t.Errorf("the row written over is %+v, want made at %s and not before %s", got[0], queuedAt, later.NotBefore)
			}
		}},
		{"a row put done ends, and done on none writes nothing", func(t *testing.T, q spec.QueueRows) {
			t.Helper()
			putQueued(t, q, waiting(builder, queuedAt), waiting(hub, queuedAt))
			done := waiting(builder, queuedAt)
			done.State = spec.QueueDone
			putQueued(t, q, done, done)
			opens(t, q, fleet, []int64{2}, []string{hub})
			putQueued(t, q, waiting(builder, queuedAt.Add(time.Hour)))
			opens(t, q, fleet, []int64{2, 3}, []string{hub, builder})
		}},
		{"one fleet's queue is not another's", func(t *testing.T, q spec.QueueRows) {
			t.Helper()
			putQueued(t, q, waiting(builder, queuedAt))
			opens(t, q, "tidy", nil, nil)
		}},
	})
}

// The machine the suite's starts are queued for, and its second agent.
const (
	queuedOn = "box"
	hub      = "hub"
)

//nolint:gochecknoglobals // the suite's data, read only
var queuedAt = time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)

// waiting is agent's start in the suite's fleet, waiting, made at at.
func waiting(agent string, at time.Time) spec.Queued {
	return spec.Queued{Project: fleet, Action: "start", Agent: agent, Machine: queuedOn, State: spec.QueueWaiting, CreatedAt: at}
}

func putQueued(t *testing.T, q spec.QueueRows, rows ...spec.Queued) {
	t.Helper()
	for _, r := range rows {
		if err := q.PutQueued(t.Context(), r); err != nil {
			t.Fatalf("put %+v: %v", r, err)
		}
	}
}

// opens fails unless project's open rows are seqs, of agents, in that
// order, and gives them.
func opens(t *testing.T, q spec.QueueRows, project string, seqs []int64, agents []string) []spec.Queued {
	t.Helper()
	got, err := q.Queued(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	var gotSeqs []int64
	var gotAgents []string
	for _, r := range got {
		gotSeqs, gotAgents = append(gotSeqs, r.Seq), append(gotAgents, r.Agent)
	}
	if !slices.Equal(gotSeqs, seqs) || !slices.Equal(gotAgents, agents) {
		t.Errorf("%s's open rows are %v of %v, want %v of %v", project, gotSeqs, gotAgents, seqs, agents)
	}
	return got
}
