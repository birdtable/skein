package hooks

import (
	"errors"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Turn is where an event stands in a step: a prompt in, a
// stop out.
type Turn int

// The places an event takes in a turn.
const (
	// During is any event but the two that bound a turn: it carries the
	// open step, and none between turns.
	During Turn = iota
	// Opens is the prompt that starts a turn: it mints the next step.
	Opens
	// Closes is the stop that ends one: it carries the step it closes.
	Closes
	// Reopens is a stop the hook blocked: the turn goes on, so the step it
	// closed is open again.
	Reopens
	// Outside is a session's start and end, no turn's: it carries none.
	Outside
)

// TurnOf is where a native event stands in a turn.
func TurnOf(event string) Turn {
	switch event {
	case EvUserPromptSubmit:
		return Opens
	case EvStop, EvStopFailure:
		return Closes
	case EvSessionStart, EvSessionEnd:
		return Outside
	}
	return During
}

// StepID is the id of a session's nth step: the session id and the count,
// so two sessions never share one and a resumed session goes on counting.
func StepID(session string, n int) string { return spec.StepID(session, n) }

// Stamp is the step an event of session at t carries, from the binding b,
// and the binding to write back for it, nil when nothing changed. A
// binding of another session stamps nothing: its counter is not this
// session's.
func Stamp(b bound.Binding, session string, t Turn) (string, *bound.Binding) {
	if session == "" || b.SessionID != session || t == Outside {
		return "", nil
	}
	switch t {
	case Opens:
		b.Step++
		b.InTurn = true
		return StepID(session, b.Step), &b
	case Closes:
		if !b.InTurn {
			return "", nil
		}
		b.InTurn = false
		return StepID(session, b.Step), &b
	case Reopens:
		if b.InTurn || b.Step == 0 {
			return "", nil
		}
		b.InTurn = true
		return StepID(session, b.Step), &b
	}
	if !b.InTurn {
		return "", nil
	}
	return StepID(session, b.Step), nil
}

// errNoBinding is a hook handed no reader or writer of the binding.
var errNoBinding = errors.New("no binding store")

// Step is the step id the session's event at t carries, read from the
// agent's binding and the counter written back on a prompt or a stop. Any
// failure is "" and the error, which the hook drops: it spools the event
// with no step and exits 0 (R9). A session started as an instance of a
// kind writes no binding, so it counts nothing.
func (d Deps) Step(session string, t Turn) (string, error) {
	if d.Bound == nil || d.Bind == nil || d.Env.InstanceOf != "" || t == Outside {
		return "", errNoBinding
	}
	b, err := d.Bound(d.Dirs, d.Env.Project, d.Env.Agent)
	if err != nil {
		return "", err
	}
	return d.stepFrom(b, session, t)
}
