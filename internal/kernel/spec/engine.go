package spec

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Where skein-engine's socket is, in the folder EngineSocketFolder of the
// sockets folder the Engine chose (the run folder, else its own temp folder
// for skein), and the paths of the calls it answers: the agent-state, seen
// and orchestrator paths are the writes of an owned fleet's rows, and the
// agents path their read. Only the Engine chooses that folder: it writes
// its socket's path to EngineSocketRecord, in the Engine's own folder of
// skein's state folder (EngineSocketFolder), which every client reads.
// EngineLockName is the engine's lock, in skein's state folder itself.
const (
	EngineLockName         = "engine.lock"
	EngineSocketFolder     = "engine"
	EngineSocketName       = "engine.sock"
	EngineSocketRecord     = "socket"
	EngineUpPath           = "/up"
	EngineToolWaitingPath  = "/tool-waiting"
	EngineFleetsPath       = "/fleets"
	EngineOwnPath          = "/own"
	EngineLetGoPath        = "/let-go"
	EngineAgentStatePath   = "/agent-state"
	EngineAgentRoundPath   = "/agent-round"
	EngineSeenPath         = "/seen"
	EngineAgentsPath       = "/agents"
	EngineOrchestratorPath = "/orchestrator"
)

// EngineFleetQuery is the query key of a GET that names its fleet, as the
// pending commands, the given copies and the ledger do.
const EngineFleetQuery = "fleet"

// EngineKeptQuery is the query key by which a fleet's worker, asking for
// its next Command, says whether it takes its fleet to be kept: "true" or
// "false". The engine answers at once where that is not so any more.
const EngineKeptQuery = "kept"

// EngineStartWait is how long a command waits for the socket of an Engine
// whose program runs to answer "up": a slow start's time. One the login
// service starts is given the unit's pause too (ServiceRestart.StartWait).
const EngineStartWait = 30 * time.Second

// EngineWriteWait is the longest a write through skein-engine's socket may
// take, and what a command gives one: the Engine commits it through the
// fleet's one writer, behind the lock its list's follow holds, and the first
// write to a fleet with no database yet makes it, which a loaded machine
// takes seconds over. A hook's write keeps its own budget (R9).
const EngineWriteWait = 30 * time.Second

// The messages skein-engine's socket takes and gives, as JSON. Each carries
// Contract, DoorVersion, the one number they carry: the engine refuses
// a request of another door number.

// EngineUp answers "are you up": the contract the engine speaks.
type EngineUp struct {
	Contract int `json:"contract"`
}

// EngineOwn asks the engine to own a fleet: its name, as skein.toml allows
// a project's, its roster file, an absolute path, and the environment its
// worker runs in over the engine's own. Owned again with the same file and
// another environment, the fleet's worker takes the new one.
type EngineOwn struct {
	Contract int               `json:"contract"`
	Name     string            `json:"name"`
	File     string            `json:"file"`
	Env      map[string]string `json:"env,omitempty"`
}

// EngineLetGo asks the engine to let the fleet it owns by Name go.
type EngineLetGo struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
}

// EngineFleet is a fleet the engine owns: its name, its roster file, the
// environment its worker runs in and since when.
type EngineFleet struct {
	Name  string            `json:"name"`
	File  string            `json:"file"`
	Env   map[string]string `json:"env,omitempty"`
	Since time.Time         `json:"since"`
}

// EngineFleets answers an own, a let-go and the read of what the engine
// owns: every fleet it owns after the call, by name. Refused is why it does
// not own each fleet its list names all the same, by name.
type EngineFleets struct {
	Contract int               `json:"contract"`
	Fleets   []EngineFleet     `json:"fleets"`
	Refused  map[string]string `json:"refused,omitempty"`
}

// EngineRefusal is a request the engine refused, and why.
type EngineRefusal struct {
	Contract int    `json:"contract"`
	Error    string `json:"error"`
}

// ErrEngineDown is skein-engine's socket that is not there or takes no
// call: no engine is up to answer.
var ErrEngineDown = errors.New(EngineTitle + " does not answer on its socket") //nolint:staticcheck // ST1005: it opens with a name

// ErrEngineNeverRan is the ErrEngineDown of a state folder in which no
// engine has recorded a socket: nothing was ever written to its databases.
var ErrEngineNeverRan = fmt.Errorf("%w: no engine has run here", ErrEngineDown)

// ErrEngineRestarting is the ErrEngineDown of an engine that is starting or
// stopping: its socket takes no call while its lock is held, or whoever
// stopped it left the mark that it is coming back (EngineRestartFile). A hook
// waits for it before it refuses; every other caller takes it as down.
var ErrEngineRestarting = fmt.Errorf("%w: it is restarting", ErrEngineDown)

// ErrDoorMismatch is a message across the Engine's door that one side
// refused for another door number than its own. Its error's text is
// reasons.DoorMismatch, which a refused tool call says as it is.
var ErrDoorMismatch = errors.New("door mismatch")

// EngineSpeaks is the door number of the Engine whose answer err refuses,
// where err is an ErrDoorMismatch that read it.
func EngineSpeaks(err error) (int, bool) {
	var m interface{ EngineSpeaks() int }
	if !errors.Is(err, ErrDoorMismatch) || !errors.As(err, &m) || m.EngineSpeaks() == 0 {
		return 0, false
	}
	return m.EngineSpeaks(), true
}

// ErrEngineNotAsked is a hook's question skein-engine is up for and says is
// not its own, a runtime or an event it does not answer. The hook refuses a
// tool call it asked about, as with no answer.
var ErrEngineNotAsked = errors.New(EngineTitle + " does not answer this question") //nolint:staticcheck // ST1005: it opens with a name

// ErrEngineSlow is a question skein-engine did not answer in time while it
// was up: its lock was held when the wait ended. Nothing needs starting.
var ErrEngineSlow = errors.New(EngineTitle + " is up but gave no answer in time") //nolint:staticcheck // ST1005: it opens with a name

// ErrFleetNotSetUp is a hook's question for a fleet with no database on
// this machine and never set up on it, which the engine keeps no rows for.
var ErrFleetNotSetUp = errors.New("was never set up on this machine")

// ErrOrcaDown is a launcher call that found Orca not running, or not
// answering.
var ErrOrcaDown = errors.New("orca is not running")

// ErrEngineNotOwned is a let-go of a fleet the engine does not own.
var ErrEngineNotOwned = errors.New(EngineTitle + " does not own that fleet") //nolint:staticcheck // ST1005: it opens with a name

// An EngineDoor is a client of skein-engine's socket, as cmd/skein wires
// it. Each call is one request: Up asks "are you up" and holds the answer
// to DoorVersion, Own asks the engine to own a fleet and LetGo to let
// one go, each answering every fleet it owns after the call, as Fleets
// does with no change. Await waits,
// until by, for the socket to take a call, then asks Up. Apply hands a
// Command to the fleet's worker through the engine, ErrEngineNoWorker
// where it has none, and Applied waits up to wait for what was done with
// it, false where it is not done yet. A socket that
// does not answer is ErrEngineDown, a let-go of a fleet not owned is
// ErrEngineNotOwned, and any other refusal is the engine's words.
type EngineDoor interface { //nolint:iface // port: the engine's client implements it and the commands call it, outside this package
	Up(ctx context.Context) error
	Fleets(ctx context.Context) (EngineFleets, error)
	Own(ctx context.Context, f Fleet) (EngineFleets, error)
	LetGo(ctx context.Context, name string) (EngineFleets, error)
	Await(ctx context.Context, by time.Time) error
	Apply(ctx context.Context, c EngineCommand) (EngineQueued, error)
	Applied(ctx context.Context, id string, wait time.Duration) (EngineApplied, bool, error)
}

// An AgentRound is what one round of a fleet's worker writes of the agents of
// Project on Machine. Each of Rows is a sight, written whole. Each of Seen is
// a sign of life: its Seen moves the row held forward and nothing else of it,
// and where no row is held for the agent on Machine it is written whole.
type AgentRound struct {
	Project string
	Machine string
	Rows    []AgentState
	Seen    []AgentState
}

// RoundRows writes a round's agent_state rows in one message, all of them in
// one transaction. A row the record refuses is left out, the others are
// written, and it is ErrRefusedRow.
type RoundRows interface { //nolint:iface // the worker's rows and the engine's both take it
	PutAgentRound(ctx context.Context, r AgentRound) error
}

// EngineRows are the writes of a fleet's rows, as a worker sends them to
// skein-engine's socket: each returns once the engine's one writer has
// committed it. PutOrchestrator records the one place that orchestrates
// the fleet, ErrRefusedRow where the record refuses it; PutAgentState
// writes an agent_state row whole; SeeAgent moves an agent's last seen time
// forward, and is ErrNoAgentState when the agent has no row on machine.
// PutQueued writes one row of the fleet's queue, and Queued reads its rows
// not done; PutTimer sets one of its timers. A socket that does not answer
// is ErrEngineDown.
type EngineRows interface { //nolint:iface // port: the engine's client implements it and the worker calls it, outside this package
	PutOrchestrator(ctx context.Context, o Orchestrator) error
	PutAgentState(ctx context.Context, a AgentState) error
	SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error
	QueueRows
	PutTimer(ctx context.Context, t Timer) error
}

// EngineAgentRound puts a round's agent_state rows into the fleet of its
// project: AgentRound, its rows as EngineAgentState.
type EngineAgentRound struct {
	Contract int                `json:"contract"`
	Project  string             `json:"project"`
	Machine  string             `json:"machine"`
	Rows     []EngineAgentState `json:"rows,omitempty"`
	Seen     []EngineAgentState `json:"seen,omitempty"`
}

// Round is m's round, each row of m's project and machine.
func (m EngineAgentRound) Round() AgentRound {
	of := func(in []EngineAgentState) (out []AgentState) {
		for _, r := range in {
			a := r.Row()
			a.Project, a.Machine = m.Project, m.Machine
			out = append(out, a)
		}
		return out
	}
	return AgentRound{Project: m.Project, Machine: m.Machine, Rows: of(m.Rows), Seen: of(m.Seen)}
}

// EngineAgentState puts an agent's agent_state row whole into the fleet of
// its project, as the Host of the machine hosting it saw it: the fields of
// AgentState, Wake left out when no wake is set.
type EngineAgentState struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Agent    string    `json:"agent"`
	Machine  string    `json:"machine"`
	State    string    `json:"state"`
	Session  string    `json:"session,omitempty"`
	Launcher string    `json:"launcher"`
	Since    time.Time `json:"since"`
	Seen     time.Time `json:"seen"`
	Wake     time.Time `json:"wake,omitzero"`
}

// Row is m's agent_state row.
func (m EngineAgentState) Row() AgentState {
	return AgentState{Project: m.Project, Agent: m.Agent, Machine: m.Machine, State: m.State, Session: m.Session,
		Launcher: m.Launcher, Since: m.Since, Seen: m.Seen, Wake: m.Wake}
}

// EngineSeen is a sign of life: Agent of Project, hosted on Machine, was
// seen alive At.
type EngineSeen struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	Machine  string    `json:"machine"`
	Agent    string    `json:"agent"`
	At       time.Time `json:"at"`
}

// EngineDone answers a write the engine has committed.
type EngineDone struct {
	Contract int `json:"contract"`
}

// EngineAgentsAsk asks for the agent_state rows of the fleet Project, one
// the engine owns.
type EngineAgentsAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineAgents answers it: the fleet's agent_state rows as they have
// committed, by agent, empty where it has none.
type EngineAgents struct {
	Contract int                `json:"contract"`
	Rows     []EngineAgentState `json:"rows"`
}

// AgentStates is a's rows as the read answers them.
func AgentStates(a []AgentState) EngineAgents {
	out := EngineAgents{Contract: DoorVersion, Rows: make([]EngineAgentState, 0, len(a))}
	for _, r := range a {
		out.Rows = append(out.Rows, EngineAgentState{Contract: DoorVersion, Project: r.Project, Agent: r.Agent, Machine: r.Machine,
			State: r.State, Session: r.Session, Launcher: r.Launcher, Since: r.Since, Seen: r.Seen, Wake: r.Wake})
	}
	return out
}

// EngineReads are the reads of a fleet's rows from skein-engine's socket.
// AgentStates are the fleet project's agent_state rows, by agent, and
// EventsOfKind its event rows of one kind, or of every kind when "", over a
// span, oldest first. A socket
// that does not answer is ErrEngineDown, a fleet it does not own
// ErrEngineNotOwned.
type EngineReads interface { //nolint:iface // port: the engine's client implements it and status calls it, outside this package
	AgentStates(ctx context.Context, project string) ([]AgentState, error)
	EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]SpoolEvent, error)
	EngineLastHooks // each session's last hook event (enginelasthooks.go)
	EngineContexts  // each agent's context, from its transcripts (enginecontexts.go)
	// OpenNotices is the fleet's notice rows that are not closed.
	OpenNotices(ctx context.Context, project string) ([]Notice, error)
}

// EngineToolWaiting answers EngineToolWaitingPath: whether a hook's question
// is at the engine now, its tool call waiting for the answer. A database holds
// everything for a moment at a compaction's end, so it compacts while none is.
type EngineToolWaiting struct {
	Contract int  `json:"contract"`
	Waiting  bool `json:"waiting"`
}
