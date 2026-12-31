package spec

// SrcHook is the Src of an event a session's hook put.
const SrcHook = "hook"

// An EventToStamp is a hook's event its hook stamped with no run, config or
// step, as the hook's own process sends it. The database stamps it from the
// agent's binding in the transaction that keeps it, on the condition that the
// binding is the event's session: under another's, or none, the event is
// kept as it came. It moves no agent's state: a session's start or end that
// does is an AgentChange, and one sent as this leaves the agent's row behind.
type EventToStamp struct {
	Event   SpoolEvent
	Payload []byte
}

// OfAgent is whether e is a hook's event of a named agent's session: an
// instance of a kind has no binding.
func (e SpoolEvent) OfAgent() bool {
	return e.Src == SrcHook && e.Project != "" && e.Agent != "" && e.Session != "" && e.InstanceOf == ""
}

// ToStamp is whether e is to be stamped from its agent's binding.
func (e SpoolEvent) ToStamp() bool {
	return e.OfAgent() && e.Step == "" && e.RunID == "" && e.ConfigVer == ""
}

// StampedBy is e with the run, config and open step of b, or e as it is
// where b is another session's.
func (e SpoolEvent) StampedBy(b Binding) SpoolEvent {
	if b.SessionID != e.Session {
		return e
	}
	e.RunID, e.ConfigVer = b.RunID, b.Config
	if b.InTurn {
		e.Step = StepID(e.Session, b.Step)
	}
	return e
}
