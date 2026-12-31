//go:build cgo

package store

// A session's start and the binding it makes, kept as one message with its
// condition (spec.SessionBind). What the binding is, is decided before the
// write is queued, so no rule of the Engine's runs in the transaction.

import (
	"context"
	"database/sql"
	"errors"
	"maps"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// BindSession keeps s's event, and s's binding where it brings one, in one
// transaction, if the agent's binding is still the one s was decided over:
// else it is a *spec.BindingInTheWay with the binding there, and nothing is
// written. A start already kept is taken in again unchanged and binds
// nothing.
func (w *Writer) BindSession(ctx context.Context, s spec.SessionBind) error {
	return w.bindSession(ctx, w.in, w.requests, s)
}

// bindSession is BindSession, queued on q.
func (w *Writer) bindSession(ctx context.Context, q chan job, l *lane, s spec.SessionBind) error {
	fields, err := checkEvent(s.Event, s.Payload)
	if err != nil {
		return err
	}
	wr := func(ctx context.Context, tx *sql.Tx) error {
		kept, err := eventKept(ctx, tx, s.Event.ID)
		if err != nil {
			return err
		}
		if !kept {
			if err := overHeld(ctx, tx, s); err != nil {
				return err
			}
			if s.Bind != nil {
				if err := keepBinding(ctx, tx, *s.Bind); err != nil {
					return err
				}
			}
		}
		return putEventRow(ctx, tx, s.Event, fields, s.Payload)
	}
	return w.queueOn(ctx, q, l, eventsTable, w.keepingHooks(wr, s.Event))
}

// overHeld is s's condition in tx: nil where the agent's binding is the one
// s was decided over.
func overHeld(ctx context.Context, tx *sql.Tx, s spec.SessionBind) error {
	var held *spec.Binding
	switch b, err := bindingOf(ctx, tx, s.Event.Project, s.Event.Agent); {
	case err == nil:
		held = &b
	case errors.Is(err, spec.ErrNoBinding):
	case s.OverUnread:
		return nil
	default:
		return err
	}
	if s.OverUnread || !spec.SameBinding(held, s.Over) {
		return &spec.BindingInTheWay{Agent: s.Event.Agent, Held: held}
	}
	return nil
}

// putStart puts the session's start e as binder says of its agent's binding,
// read before the write is queued. Where another binding came in between,
// binder is asked again over that one, until its answer is kept or ctx ends.
func (w *Writer) putStart(ctx context.Context, q chan job, l *lane, binder StartBinder, e spec.SpoolEvent, payload []byte) error {
	old, err := bindingOf(ctx, w.s.db, e.Project, e.Agent)
	for {
		s := boundStart(binder, e, payload, old, err)
		err = w.bindSession(ctx, q, l, s)
		var way *spec.BindingInTheWay
		if !errors.As(err, &way) {
			return err
		}
		old, err = spec.Binding{}, spec.ErrNoBinding
		if way.Held != nil {
			old, err = *way.Held, nil
		}
	}
}

// boundStart is e as binder has it kept over old, its agent's binding as it
// was read with err: the event of the binding's run (a resume keeps its
// run), its data saying what was kept.
func boundStart(binder StartBinder, e spec.SpoolEvent, payload []byte, old spec.Binding, err error) spec.SessionBind {
	s := spec.SessionBind{Event: e, Payload: payload}
	switch {
	case err == nil:
		s.Over = &old
	case !errors.Is(err, spec.ErrNoBinding):
		s.OverUnread = true
	}
	b, put, note := binder(e, old, err)
	if put {
		s.Bind, s.Event.RunID = &b, b.RunID
	}
	if note == "" {
		return s
	}
	noted := s.Event
	noted.Data = maps.Clone(e.Data)
	if noted.Data == nil {
		noted.Data = map[string]any{}
	}
	noted.Data["binding"] = note
	if _, err := eventFields(noted); err == nil {
		s.Event = noted
	}
	return s
}
