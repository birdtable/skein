package spec

import (
	"errors"
	"time"
)

// An AgentState is one agent as it is now, on the machine that hosts it:
// one row of the record's agent_state, which the Host role of that machine
// writes into the fleet's database.
type AgentState struct {
	Project string
	Agent   string
	// Machine is the machine hosting the agent.
	Machine string
	// State is AgentRunning, AgentParked or AgentStopped.
	State string
	// Session is the agent's current session, "" when it has none.
	Session  string
	Launcher string
	// Since is when the agent came to State.
	Since time.Time
	// Seen is the last time the agent was seen alive: its sign of life.
	Seen time.Time
	// Wake is when to wake a parked agent, zero when no wake is set.
	Wake time.Time
}

// The states an AgentState holds, as the record's CHECK lists them.
const (
	AgentRunning = "running"
	AgentParked  = "parked"
	AgentStopped = "stopped"
)

// ErrNoAgentState is a change to an agent's state on a machine whose
// fleet's database holds no row for that agent there.
var ErrNoAgentState = errors.New("no agent_state row for the agent on this machine")
