package spec

import "time"

// The messages skein-engine's socket takes and gives, as JSON. Each carries
// Contract, ContractVersion, the one number they carry: the engine refuses
// a request of another contract.

// EngineUp answers "are you up": the contract the engine speaks.
type EngineUp struct {
	Contract int `json:"contract"`
}

// EngineOwn asks the engine to own a fleet: its name, as skein.toml allows
// a project's, and its roster file, an absolute path.
type EngineOwn struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
	File     string `json:"file"`
}

// EngineLetGo asks the engine to let the fleet it owns by Name go.
type EngineLetGo struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
}

// EngineFleet is a fleet the engine owns: its name, its roster file and
// since when.
type EngineFleet struct {
	Name  string    `json:"name"`
	File  string    `json:"file"`
	Since time.Time `json:"since"`
}

// EngineFleets answers an own, a let-go and the read of what the engine
// owns: every fleet it owns after the call, by name.
type EngineFleets struct {
	Contract int           `json:"contract"`
	Fleets   []EngineFleet `json:"fleets"`
}

// EngineRefusal is a request the engine refused, and why.
type EngineRefusal struct {
	Contract int    `json:"contract"`
	Error    string `json:"error"`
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
