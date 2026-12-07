package door

// The writes of an owned fleet's rows: each a POST of one message of
// kernel/spec's that names its fleet, committed through that fleet's one
// writer before it is answered with spec.EngineDone. A route is one call of
// write in rowRoutes, and its write one method of Rows. The read of its
// agent_state rows is a POST of spec.EngineAgentsAsk, and of its event
// rows one of spec.EngineEventsAsk, held as the writes are, answered with what has committed.

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The writes' paths.
const (
	AgentStatePath = spec.EngineAgentStatePath
	SeenPath       = spec.EngineSeenPath
	AgentsPath     = spec.EngineAgentsPath
)

// Rows are a fleet's rows, as its one writer commits them: each call
// returns once its write has committed, or with why it did not.
type Rows interface {
	// PutAgentState writes an agent_state row whole.
	PutAgentState(ctx context.Context, a spec.AgentState) error
	// SeeAgent moves an agent's last seen time forward to at, and is
	// spec.ErrNoAgentState when the agent has no row on machine.
	SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error
	// AgentStates are the fleet project's agent_state rows, by agent, as
	// they have committed.
	AgentStates(ctx context.Context, project string) ([]spec.AgentState, error)
	// EventsOfKind are the fleet project's event rows of kind from from to
	// to, inclusive, oldest first, as they have committed.
	EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error)
	// PutOrchestrator records the one place that orchestrates the fleet, in
	// place of the one recorded before, and is spec.ErrRefusedRow for a
	// row the record does not allow.
	PutOrchestrator(ctx context.Context, o spec.Orchestrator) error
	// LedgerLines writes the chain of machine, every machine's where
	// machine is "", to w as the ledger file holds its lines (ledger.go).
	LedgerLines(ctx context.Context, machine string, w io.Writer) error
	spec.WaitRecord // the CI waits kept (kept.go)
}

// rowRoutes adds each write of a fleet's rows to mux, reaching k.
func rowRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, AgentStatePath, func(m *spec.EngineAgentState) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAgentState) error {
			return r.PutAgentState(ctx, m.Row())
		})
	write(mux, k, SeenPath, func(m *spec.EngineSeen) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineSeen) error {
			return r.SeeAgent(ctx, m.Project, m.Machine, m.Agent, m.At)
		})
	mux.HandleFunc("POST "+AgentsPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineAgentsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Rows(m.Project)
		var got []spec.AgentState
		if err == nil {
			got, err = rows.AgentStates(r.Context(), m.Project)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.AgentStates(got))
	})
	mux.HandleFunc("POST "+spec.EngineEventsOfKindPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineEventsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Rows(m.Project)
		got := []spec.SpoolEvent{}
		if err == nil {
			var found []spec.SpoolEvent
			found, err = rows.EventsOfKind(r.Context(), m.Project, m.Kind, m.From, m.To)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineEventRows{Contract: spec.ContractVersion, Events: got})
	})
	write(mux, k, OrchestratorPath, orchestratorHead, putOrchestrator)
	keptRoutes(mux, k)
}

// write answers a POST at path of the message M: read and held to the
// contract as every call's is, then the fleet it names found among k's and
// do's write committed there, or refused with the status its error names.
// head gives where M holds its contract, and the fleet it names.
func write[M any](mux *http.ServeMux, k Keeper, path string, head func(*M) (contract *int, fleet string), do func(context.Context, Rows, *M) error) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var m M
		contract, _ := head(&m)
		if !read(w, r, &m, contract) {
			return
		}
		_, fleet := head(&m) // read since the body was
		rows, err := k.Rows(fleet)
		if err == nil {
			err = do(r.Context(), rows, &m)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineDone{Contract: spec.ContractVersion})
	})
}
