package spec

import (
	"context"
	"time"
)

// The socket's calls on the starts a Host holds: its host_queue rows, and
// the Orchestrator's queue row of a start it holds.
const (
	EngineHoldStartPath  = "/host-queue/hold"
	EngineHeldStartsPath = "/host-queue/held"
	EngineDropStartPath  = "/host-queue/drop"
	EngineHoldQueuedPath = "/queue/held"
	EngineDoneQueuedPath = "/queue/done"
)

// EngineHoldStart writes one host_queue row: the fields of HostQueued.
type EngineHoldStart struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Machine  string    `json:"machine"`
	Agent    string    `json:"agent"`
	WaitsFor string    `json:"waits_for"`
	Reason   string    `json:"reason"`
	Since    time.Time `json:"since"`
}

// Row is m's host_queue row.
func (m EngineHoldStart) Row() HostQueued {
	return HostQueued{Project: m.Project, Machine: m.Machine, Agent: m.Agent, WaitsFor: m.WaitsFor, Reason: m.Reason, Since: m.Since}
}

// HoldStartOf is the message that writes q, of this binary's contract.
func HoldStartOf(q HostQueued) EngineHoldStart {
	return EngineHoldStart{Contract: ContractVersion, Project: q.Project, Machine: q.Machine, Agent: q.Agent,
		WaitsFor: q.WaitsFor, Reason: q.Reason, Since: q.Since}
}

// EngineHeldStarts asks for Project's host_queue rows on Machine.
type EngineHeldStarts struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Machine  string `json:"machine"`
}

// EngineHeld answers EngineHeldStarts: the rows, the oldest first, each as
// the message that writes it.
type EngineHeld struct {
	Contract int               `json:"contract"`
	Starts   []EngineHoldStart `json:"starts"`
}

// EngineDropStart removes the host_queue row of Agent of Project on Machine.
type EngineDropStart struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Machine  string `json:"machine"`
	Agent    string `json:"agent"`
}

// EngineHoldQueued marks Agent's waiting start or wake in Project's queue as
// held by the Host of Machine.
type EngineHoldQueued struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Agent    string `json:"agent"`
	Machine  string `json:"machine"`
}

// EngineDoneQueued marks Agent's held start or wake in Project's queue done.
type EngineDoneQueued struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Agent    string `json:"agent"`
}

// HeldQueue is the Orchestrator's queue as a Host that holds a start writes
// it. HoldQueued marks agent's waiting start or wake held by the Host of
// machine, and DoneQueued its held one done, for a start released that ran
// or one withdrawn. Each is nil where there is no such row.
type HeldQueue interface {
	HoldQueued(ctx context.Context, project, agent, machine string) error
	DoneQueued(ctx context.Context, project, agent string) error
}

// EngineHostQueue is a fleet's held starts as the Host reaches them through
// skein-engine's socket: its host_queue rows and the queue rows of what it
// holds. A socket that does not answer is ErrEngineDown.
type EngineHostQueue interface { //nolint:iface // port: the engine's client implements it and the Host calls it, outside this package
	HostQueue
	HeldQueue
}
