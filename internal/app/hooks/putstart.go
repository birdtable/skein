package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"maps"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// StartRows are what a start is put through: its agent's binding read, and
// the start written with the binding it makes.
type StartRows interface {
	Binding(ctx context.Context, project, agent string) (spec.Binding, error)
	BindSession(ctx context.Context, s spec.SessionBind) error
}

// Binds is whether e is a session's start of an agent, which PutStart puts.
func Binds(e spec.SpoolEvent) bool {
	return e.Kind == spec.SpoolSessionStart && e.OfAgent()
}

// PutStart puts the session's start e into rows with the binding it makes
// (BindAtStart), in one write that holds only while the agent's binding is
// the one read here. Where another came in between, it is decided again over
// that one, until its answer is kept or ctx ends.
func PutStart(ctx context.Context, rows StartRows, e spec.SpoolEvent, payload []byte, alive spec.Liveness) error {
	old, err := rows.Binding(ctx, e.Project, e.Agent)
	for {
		err = rows.BindSession(ctx, startOver(e, payload, old, err, alive))
		way, ok := errors.AsType[*spec.BindingInTheWay](err)
		if !ok {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		old, err = spec.Binding{}, spec.ErrNoBinding
		if way.Held != nil {
			old, err = *way.Held, nil
		}
	}
}

// startOver is e as it is kept over old, its agent's binding as it was read
// with err: the event of the binding's run (a resume keeps its run), its
// data saying what was kept where a row still holds that.
func startOver(e spec.SpoolEvent, payload []byte, old spec.Binding, err error, alive spec.Liveness) spec.SessionBind {
	s := spec.SessionBind{Event: e, Payload: payload}
	switch {
	case err == nil:
		s.Over = &old
	case !errors.Is(err, spec.ErrNoBinding):
		s.OverUnread = true
	}
	b, put, note := BindAtStart(e, old, err, alive)
	if put {
		s.Bind, s.Event.RunID = &b, b.RunID
	}
	if note == "" {
		return s
	}
	data := maps.Clone(e.Data)
	if data == nil {
		data = map[string]any{}
	}
	data["binding"] = note
	if raw, err := json.Marshal(data); err == nil && len(raw) <= unsent.MaxFields {
		s.Event.Data = data
	}
	return s
}
