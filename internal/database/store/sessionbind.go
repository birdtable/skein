//go:build cgo

package store

// A session's start and the binding it makes, kept as one message with its
// condition (spec.SessionBind). What the binding is, is decided before the
// write is queued, so no rule of the Engine's runs in the transaction.

import (
	"context"
	"database/sql"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// BindSession keeps s's event, and s's binding where it brings one, in one
// transaction, if the agent's binding is still the one s was decided over:
// else it is a *spec.BindingInTheWay with the binding there, and nothing is
// written. The agent's row goes in with them as PutEvent has it. A start
// already kept is taken in again unchanged and binds nothing.
func (w *Writer) BindSession(ctx context.Context, s spec.SessionBind) error {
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
	wr = w.keepingHooks(wr, s.Event)
	return w.putMoving(ctx, w.in, w.requests, s.Event, wr)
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
