package hooks

import "github.com/birdtable/skein/internal/app/bound"

// stamps are what a spool line takes from the agent's binding: the turn's
// step, and the run id and config hash the start wrote there from
// SKEIN_RUN and SKEIN_CONFIG.
type stamps struct {
	step, run, config string
}

// stampsOf is the stamps a line of session's event at t carries, from one
// read of the binding through the run's Dirs, never the agent's latest
// config. A binding that cannot be read, or is another session's, and a
// session started as an instance of a kind, which writes no binding, stamp
// nothing: the fields stay empty, never invented, and the line is spooled
// all the same (R9). The step is counted as Step counts it.
func (d Deps) stampsOf(session string, t Turn) stamps {
	if d.Bound == nil || d.Env.InstanceOf != "" || session == "" {
		return stamps{}
	}
	b, err := d.Bound(d.Dirs, d.Env.Project, d.Env.Agent)
	if err != nil || b.SessionID != session {
		return stamps{}
	}
	step, _ := d.stepFrom(b, session, t) //nolint:errcheck // fails open (R9)
	return stamps{step: step, run: b.RunID, config: b.Config}
}

// stepFrom is Step's count over a binding already read: the step id, and
// the counter written back on a prompt or a stop.
func (d Deps) stepFrom(b bound.Binding, session string, t Turn) (string, error) {
	if d.Bind == nil || t == Outside {
		return "", errNoBinding
	}
	id, next := Stamp(b, session, t)
	if next == nil {
		return id, nil
	}
	if err := d.Bind(d.Dirs, *next); err != nil {
		return "", err
	}
	return id, nil
}
