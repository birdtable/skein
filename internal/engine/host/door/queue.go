package door

// A fleet's queue and timers, as its Orchestrator writes them: POST
// QueueRowPath puts one queue row, POST QueueOpenPath reads the rows not
// done, and POST TimerPath sets one timer, each through the fleet's one
// writer, a row the record refuses a 400.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The queue's and timers' paths.
const (
	QueueRowPath  = spec.EngineQueueRowPath
	QueueOpenPath = spec.EngineQueueOpenPath
	TimerPath     = spec.EngineTimerPath
)

// queueRoutes adds the queue's put and read and the timers' put to mux,
// the fleets k owns.
func queueRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, QueueRowPath, queueHead, putQueued)
	write(mux, k, TimerPath, timerHead, putTimer)
	reads(mux, k, QueueOpenPath, queueAskHead, openQueue)
}

func queueAskHead(m *spec.EngineQueueAsk) (contract *int, fleet string) {
	return &m.Contract, m.Project
}

// openQueue is the fleet's queue rows not done, as the door answers them.
func openQueue(ctx context.Context, r Rows, project string) (any, error) {
	got, err := r.Queued(ctx, project)
	return spec.QueueOf(got), err
}

func queueHead(m *spec.EngineQueueRow) (contract *int, fleet string) { return &m.Contract, m.Project }

func putQueued(ctx context.Context, r Rows, m *spec.EngineQueueRow) error {
	return r.PutQueued(ctx, m.Row())
}

func timerHead(m *spec.EngineTimer) (contract *int, fleet string) { return &m.Contract, m.Project }

func putTimer(ctx context.Context, r Rows, m *spec.EngineTimer) error {
	return r.PutTimer(ctx, m.Row())
}

// reads adds path's read of a fleet's rows to mux: the message's head
// names the fleet, which k owns or the read is refused, and get answers
// from its rows.
func reads[M any](mux *http.ServeMux, k Keeper, path string, head func(*M) (*int, string),
	get func(ctx context.Context, r Rows, project string) (any, error),
) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var m M
		contract, _ := head(&m)
		if !read(w, r, &m, contract) {
			return
		}
		_, project := head(&m)
		rows, err := k.Rows(r.Context(), project)
		var got any
		if err == nil {
			got, err = get(r.Context(), rows, project)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, got)
	})
}
