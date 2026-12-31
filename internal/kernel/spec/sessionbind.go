package spec

import "fmt"

// A SessionBind is a session's start as the Engine sends it to its
// database, one message for all that is stored together: the start's event
// and the binding it makes, on the condition that the agent's binding is
// still the one the Engine decided over. The database checks the condition
// and writes both in one transaction, or refuses with a *BindingInTheWay and
// writes neither. A start whose event is kept already changes nothing.
type SessionBind struct {
	Event   SpoolEvent
	Payload []byte
	// Bind is the binding to keep, nil where the start leaves the one there.
	Bind *Binding
	// Over is the agent's binding as the Engine read it, nil for none.
	Over *Binding
	// OverUnread is that the Engine could not read it: a binding the database
	// can't read either is then written over, and one it can is in the way.
	OverUnread bool
	// State is the agent's row as the start leaves it, refused with an
	// *AgentStateInTheWay. Nil says the Engine worked it out and the start
	// moves none: the database can't tell that from a row left out, which
	// leaves the agent's row behind.
	State *AgentStateChange
}

// A BindingInTheWay is the refusal of a SessionBind: Agent's binding is not
// the one the Engine decided over. Held is the one there, nil for none, to
// decide over again.
type BindingInTheWay struct {
	Agent string
	Held  *Binding
}

func (e *BindingInTheWay) Error() string {
	if e.Held == nil {
		return fmt.Sprintf("%s's binding moved: it has none now", e.Agent)
	}
	return fmt.Sprintf("%s's binding moved: it is bound to session %s now", e.Agent, e.Held.SessionID)
}

// SameBinding is whether a and b are one binding as the record holds it: nil
// is none, a time is held to the microsecond, and the schema is the reader's.
func SameBinding(a, b *Binding) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	if (x.PID == nil) != (y.PID == nil) || (x.PID != nil && *x.PID != *y.PID) || x.At.UnixMicro() != y.At.UnixMicro() {
		return false
	}
	x.PID, x.At, x.Schema = y.PID, y.At, y.Schema
	return x == y
}
