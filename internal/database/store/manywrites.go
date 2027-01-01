//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutEvents writes puts as PutEvent writes each, in their order and in one
// transaction, so all of them are written or none: one transaction where
// PutEvent takes one an event. Each row goes in by its own statement, as PutEvent's
// does: DuckDB lays out one statement of many rows differently from one
// run to the next, and a made-up fleet is the same file for the same seed.
// One PutEvent would refuse refuses them all before the transaction, as
// spec.ErrRefusedRow. A session's start among them binds no agent: its
// binding is a message of its own (BindSession).
func (w *Writer) PutEvents(ctx context.Context, puts []spec.EventPut) error {
	return w.putEvents(ctx, w.in, w.requests, puts)
}

// PutEventsLater is PutEvents below every request, as PutEventLater is
// PutEvent: puts of which one moves its agent's state go in as a request.
func (w *Writer) PutEventsLater(ctx context.Context, puts []spec.EventPut) error {
	return w.putEvents(ctx, w.low, w.below, puts)
}

// putEvents is PutEvents, queued on q where puts move no agent's state.
func (w *Writer) putEvents(ctx context.Context, q chan job, l *lane, puts []spec.EventPut) error {
	writes := make([]write, 0, len(puts))
	var moves []agentMove
	for _, p := range puts {
		wr, err := eventWrite(p.Event, p.Payload)
		if err != nil {
			return err
		}
		writes = append(writes, w.keepingHooks(wr, p.Event))
		if m, ok := agentmarks.OfEvent(p.Event); ok {
			moves = append(moves, agentMove{project: p.Event.Project, agent: p.Event.Agent, mark: m})
		}
	}
	if len(moves) == 0 {
		return w.queueOn(ctx, q, l, eventsTable, inOrder(writes))
	}
	return w.changing(ctx, moves, func(states []spec.AgentStateChange, told func(error)) error {
		return w.queueTold(ctx, eventsTable, changingStates(states, inOrder(writes)), told)
	})
}

// AppendLines appends lines as Append appends each, in their order and in
// one transaction: each the next link of its machine's chain after the
// line before it, and all of them taken or none. It answers the head after
// the last.
func (w *Writer) AppendLines(ctx context.Context, lines [][]byte) (spec.Head, error) {
	var h spec.Head
	writes := make([]write, 0, len(lines))
	for _, l := range lines {
		writes = append(writes, appendWrite(l, &h))
	}
	if err := w.queue(ctx, inOrder(writes)); err != nil {
		return spec.Head{}, err
	}
	return h, nil
}

// inOrder is one write of writes, made in their order, the first that fails
// failing it.
func inOrder(writes []write) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		for i, wr := range writes {
			if err := wr(ctx, tx); err != nil {
				return fmt.Errorf("write %d of %d: %w", i+1, len(writes), err)
			}
		}
		return nil
	}
}
