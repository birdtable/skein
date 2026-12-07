package door

// The starts a Host holds, as its fleet's one writer keeps them: each
// host_queue row written, read and dropped, and the Orchestrator's queue
// row of a start held and then done. The worker sends them here and never
// opens a database.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hostQueueRoutes adds the held starts' calls to mux, reaching k.
func hostQueueRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, spec.EngineHoldStartPath, holdStartHead, holdStart)
	write(mux, k, spec.EngineDropStartPath, dropStartHead, dropStart)
	write(mux, k, spec.EngineHoldQueuedPath, holdQueuedHead, holdQueued)
	write(mux, k, spec.EngineDoneQueuedPath, doneQueuedHead, doneQueued)
	heldStartsRoute(mux, k)
}

// Where each message holds its contract, and the fleet it names.
func holdStartHead(m *spec.EngineHoldStart) (*int, string)   { return &m.Contract, m.Project }
func dropStartHead(m *spec.EngineDropStart) (*int, string)   { return &m.Contract, m.Project }
func holdQueuedHead(m *spec.EngineHoldQueued) (*int, string) { return &m.Contract, m.Project }
func doneQueuedHead(m *spec.EngineDoneQueued) (*int, string) { return &m.Contract, m.Project }

// holdStart writes m's host_queue row through r.
func holdStart(ctx context.Context, r Rows, m *spec.EngineHoldStart) error {
	return r.HoldStart(ctx, m.Row())
}

// dropStart removes m's host_queue row through r.
func dropStart(ctx context.Context, r Rows, m *spec.EngineDropStart) error {
	return r.DropStart(ctx, m.Project, m.Machine, m.Agent)
}

// holdQueued marks m's start in the queue held through r.
func holdQueued(ctx context.Context, r Rows, m *spec.EngineHoldQueued) error {
	return r.HoldQueued(ctx, m.Project, m.Agent, m.Machine)
}

// doneQueued marks m's held start in the queue done through r.
func doneQueued(ctx context.Context, r Rows, m *spec.EngineDoneQueued) error {
	return r.DoneQueued(ctx, m.Project, m.Agent)
}

// heldStartsRoute answers the read of a fleet's held starts on a machine,
// the oldest first.
func heldStartsRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineHeldStartsPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineHeldStarts
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Rows(m.Project)
		var held []spec.HostQueued
		if err == nil {
			held, err = rows.HeldStarts(r.Context(), m.Project, m.Machine)
		}
		if err != nil {
			refused(w, err)
			return
		}
		out := spec.EngineHeld{Contract: spec.ContractVersion, Starts: []spec.EngineHoldStart{}}
		for _, q := range held {
			out.Starts = append(out.Starts, spec.EngineHoldStart{Project: q.Project, Machine: q.Machine, Agent: q.Agent,
				WaitsFor: q.WaitsFor, Reason: q.Reason, Since: q.Since})
		}
		answer(w, http.StatusOK, out)
	})
}
