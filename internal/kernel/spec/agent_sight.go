package spec

// An AgentSight is one agent as a round read it: its state, AgentRunning,
// AgentParked or AgentStopped, the session it runs or keeps for a resume,
// and the launcher that hosts it. The Orchestrator's round makes it and the
// Host's rows sender sends it. An agent whose state could not be read has
// no sight, and nothing is sent for it (R5).
type AgentSight struct {
	Agent, State, Session, Launcher string
}
