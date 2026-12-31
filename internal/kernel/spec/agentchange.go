package spec

import "fmt"

// An AgentStateChange is an agent's row as the Engine worked it out from what
// it was told, on the condition that the row the database holds is still the
// one it was worked out over.
type AgentStateChange struct {
	To AgentState
	// Over is the row To was worked out over, nil for none.
	Over *AgentState
}

// An AgentChange is an AgentStateChange as the Engine sends it to its
// database, one message with what was told that made it, where that is kept
// too: a hook's event with its payload, or a ledger line of To's fleet with
// no place on a chain yet. The database checks the condition and writes all of it in one
// transaction, or refuses with an *AgentStateInTheWay and writes none. A
// session's start that binds its agent is a SessionBind.
type AgentChange struct {
	State   AgentStateChange
	Event   *SpoolEvent
	Payload []byte
	Line    []byte
}

// An AgentStateInTheWay is the refusal of an AgentStateChange: Agent of
// Project's row is not the one the Engine worked it out over. Held is the one
// there, nil for none, to work it out over again.
type AgentStateInTheWay struct {
	Project, Agent string
	Held           *AgentState
}

func (e *AgentStateInTheWay) Error() string {
	if e.Held == nil {
		return fmt.Sprintf("%s's state moved: it has none now", e.Agent)
	}
	return fmt.Sprintf("%s's state moved: it is %s since %s now", e.Agent, e.Held.State, e.Held.Since.UTC().Format("2006-01-02T15:04:05Z"))
}

// SameAgentState is whether a and b are one row as the record holds it: nil
// is none, and a time is held to the microsecond.
func SameAgentState(a, b *AgentState) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	if x.Since.UnixMicro() != y.Since.UnixMicro() || x.Seen.UnixMicro() != y.Seen.UnixMicro() ||
		x.Wake.IsZero() != y.Wake.IsZero() || (!x.Wake.IsZero() && x.Wake.UnixMicro() != y.Wake.UnixMicro()) {
		return false
	}
	x.Since, x.Seen, x.Wake = y.Since, y.Seen, y.Wake
	return x == y
}
