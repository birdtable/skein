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
	AgentRoundPath = spec.EngineAgentRoundPath
	SeenPath       = spec.EngineSeenPath
	AgentsPath     = spec.EngineAgentsPath
)

// agentRows are the writes of a fleet's agent_state rows.
type agentRows interface {
	spec.RoundRows // a worker's round of them
	// PutAgentState writes an agent_state row whole.
	PutAgentState(ctx context.Context, a spec.AgentState) error
	// SeeAgent moves an agent's last seen time forward to at, and is
	// spec.ErrNoAgentState when the agent has no row on machine.
	SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error
}

// Rows are a fleet's rows, as its one writer commits them: each call
// returns once its write has committed, or with why it did not.
type Rows interface {
	agentRows
	// AgentStates are the fleet project's agent_state rows, by agent, as
	// they have committed.
	AgentStates(ctx context.Context, project string) ([]spec.AgentState, error)
	// EventRows writes the fleet's event rows and reads them back.
	EventRows
	// PutOrchestrator records the one place that orchestrates the fleet, in
	// place of the one recorded before, and is spec.ErrRefusedRow for a
	// row the record does not allow.
	PutOrchestrator(ctx context.Context, o spec.Orchestrator) error
	// QueueRows writes and reads the fleet's queue (queue.go), and
	// PutTimer sets one of its timers.
	spec.QueueRows
	PutTimer(ctx context.Context, t spec.Timer) error
	// ChainRows reads the fleet's chains and keeps their anchors.
	ChainRows
	// HostRows are what the fleet's Host keeps there.
	HostRows
	// Notices are the fleet's notice rows, a watch's memory of who was
	// told what (notices.go).
	spec.Notices
}

// EventRows are a fleet's event rows: each written once, and read by kind
// and in pages.
type EventRows interface {
	// PutEvent writes e as one row found by its id, with the payload it
	// names, and is spec.ErrRefusedRow for an event the record refuses.
	PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error
	eventReads // the reads of its event rows (lasthooks.go)
	eventPages
}

// ChainRows are a fleet's chains, a machine's each, and their anchors.
type ChainRows interface {
	// LedgerAfter writes the chain of machine, every machine's where
	// machine is "", from past seq after, to w as the ledger file holds its
	// lines (ledger.go).
	LedgerAfter(ctx context.Context, machine string, after uint64, w io.Writer) error
	spec.LedgerRecorder // a command's or a hook's line (ledger.go)
	// AnchorState, PutAnchor and Anchors are spec.AnchorRecord's reads and
	// write, and every anchor and gap of machine (anchors.go).
	spec.AnchorRecord
	Anchors(ctx context.Context, machine string) ([]spec.AnchorRow, error)
}

// HostRows are what a fleet's Host keeps in the fleet's database.
type HostRows interface {
	// GivenCopies keeps what the Host was last given (given.go).
	spec.GivenCopies
	spec.WaitRecord  // the CI waits kept (kept.go)
	spec.ShownAgents // what a screen shows of each agent (agentshown.go)
	spec.AppLooks    // when a person last looked at it in the app (applook.go)
	// The starts the Host holds, and the Orchestrator's queue rows of them
	// (hostqueue.go).
	spec.HostQueue
	spec.HeldQueue
}

// rowRoutes adds each write of a fleet's rows to mux, reaching k.
func rowRoutes(mux *http.ServeMux, k Keeper) {
	//nolint:dupl // one write a route, each its own message
	write(mux, k, AgentStatePath, func(m *spec.EngineAgentState) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAgentState) error {
			return r.PutAgentState(ctx, m.Row())
		})
	//nolint:dupl // one write a route, each its own message
	write(mux, k, AgentRoundPath, func(m *spec.EngineAgentRound) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAgentRound) error {
			return r.PutAgentRound(ctx, m.Round())
		})
	write(mux, k, SeenPath, func(m *spec.EngineSeen) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineSeen) error {
			return r.SeeAgent(ctx, m.Project, m.Machine, m.Agent, m.At)
		})
	reads(mux, k, AgentsPath, agentsHead, agentStates)
	write(mux, k, OrchestratorPath, orchestratorHead, putOrchestrator)
	noticeRoutes(mux, k)
	keptRoutes(mux, k)
	appLookRoutes(mux, k)
	agentShownRoutes(mux, k)
	eventRoute(mux, k)
	eventsOfKindRoute(mux, k)
	lastHooksRoute(mux, k)
	usageRoute(mux, k)
	contextsRoute(mux)
	reportRoute(mux, k)
}

// write answers a POST at path of the message M: read and held to the
// contract as every call's is, then the fleet it names found among k's and
// do's write committed there, or refused with the status its error names.
// head gives where M holds its contract, and the fleet it names.
func write[M any](mux *http.ServeMux, k Keeper, path string, head func(*M) (contract *int, fleet string), do func(context.Context, Rows, *M) error) {
	writeUpTo(mux, k, path, maxBody, head, do)
}

// writeUpTo is write of a message of at most limit bytes.
func writeUpTo[M any](mux *http.ServeMux, k Keeper, path string, limit int64, head func(*M) (contract *int, fleet string), do func(context.Context, Rows, *M) error) {
	writeInto(mux, k.Rows, path, limit, head, do)
}

// writeInto is writeUpTo into the rows rowsOf gives for the message's fleet.
func writeInto[M any](mux *http.ServeMux, rowsOf func(context.Context, string) (Rows, error), path string, limit int64, head func(*M) (contract *int, fleet string), do func(context.Context, Rows, *M) error) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var m M
		contract, _ := head(&m)
		if !readUpTo(w, r, limit, &m, contract) {
			return
		}
		_, fleet := head(&m) // read since the body was
		rows, err := rowsOf(r.Context(), fleet)
		if err == nil {
			err = do(r.Context(), rows, &m)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineDone{Contract: spec.DoorVersion})
	})
}

func agentsHead(m *spec.EngineAgentsAsk) (contract *int, fleet string) { return &m.Contract, m.Project }

// agentStates is the fleet's agent_state rows, as the door answers them.
func agentStates(ctx context.Context, r Rows, project string) (any, error) {
	got, err := r.AgentStates(ctx, project)
	return spec.AgentStates(got), err
}
