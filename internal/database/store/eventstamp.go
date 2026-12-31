//go:build cgo

package store

// A hook's event stamped from its agent's binding as it is kept, one message
// with its condition (spec.EventToStamp).

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// StampEvent keeps m's event with the run, config and open step of its
// agent's binding, read in the transaction that writes it, where that is the
// event's session: else as it came. One kept already keeps its first row. An
// event that is no agent's, or was stamped by its hook, is
// spec.ErrRefusedRow. The agent's state stays as it is: a start or an end
// that moves it goes through ChangeAgent.
func (w *Writer) StampEvent(ctx context.Context, m spec.EventToStamp) error {
	wr, err := stampWrite(m)
	if err != nil {
		return err
	}
	return w.queueTo(ctx, eventsTable, w.keepingHooks(wr, m.Event))
}

// stampWrite is StampEvent's write, or why it is refused before the
// transaction.
func stampWrite(m spec.EventToStamp) (write, error) {
	if !m.Event.ToStamp() {
		return nil, fmt.Errorf("%w: the event %s is no agent's, or is stamped already", spec.ErrRefusedRow, m.Event.ID)
	}
	fields, err := checkEvent(m.Event, m.Payload)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		e := m.Event
		if b, err := bindingOf(ctx, tx, e.Project, e.Agent); err == nil {
			e = e.StampedBy(b)
		}
		return putEventRow(ctx, tx, e, fields, m.Payload)
	}, nil
}
