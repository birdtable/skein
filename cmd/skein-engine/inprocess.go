package main

// The ledger and the events as this process's own code reaches them: from
// the fleets' databases it holds open, through each one's writer, never over
// its own socket, so a hook's answer and a fleet's loop here (loops.go) wait
// on no request to the door they are answering behind.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // the ledger's kinds, set as cmd/skein sets them
	ledger.KindOK = words.KindOK
}

// elsewhereWait is the longest a hook's answer waits for another Engine's
// event rows.
const elsewhereWait = 100 * time.Millisecond

// rowsOf is the fleet name's rows in this process, its database opened by
// name; a read (write false) of a fleet with no database is nil and makes
// none.
type rowsOf = func(ctx context.Context, fleet string, write bool) (door.Rows, error)

// ownRows is the fleets' rows, once the Engine hands them over as it starts.
type ownRows struct{ of atomic.Pointer[rowsOf] }

// hand gives r the way to the fleets' rows.
func (r *ownRows) hand(of rowsOf) { r.of.Store(&of) }

// rows is fleet's rows; before they are handed over the Engine is not up yet.
func (r *ownRows) rows(ctx context.Context, fleet string, write bool) (door.Rows, error) {
	of := r.of.Load()
	if of == nil {
		return nil, fmt.Errorf("%s's rows are not open yet: %w", fleet, spec.ErrEngineDown)
	}
	return (*of)(ctx, fleet, write)
}

var (
	_ spec.LedgerRecorder = (*ownRows)(nil)
	_ spec.EngineLedger   = (*ownRows)(nil)
	_ spec.EnginePicker   = (*ownRows)(nil)
	_ spec.EventSource    = (*ownRows)(nil)
)

// RecordLine seals line onto its machine's chain in project's ledger.
func (r *ownRows) RecordLine(ctx context.Context, project string, line []byte) error {
	rows, err := r.rows(ctx, project, true)
	if err != nil {
		return err
	}
	return rows.RecordLine(ctx, project, line)
}

// Ledger is the chain of machine in project, whole.
func (r *ownRows) Ledger(ctx context.Context, project, machine string, w io.Writer) error {
	return r.LedgerAfter(ctx, project, machine, 0, w)
}

// LedgerAfter is Ledger from past seq after of machine's chain.
func (r *ownRows) LedgerAfter(ctx context.Context, project, machine string, after uint64, w io.Writer) error {
	rows, err := r.rows(ctx, project, false)
	if err != nil || rows == nil {
		return err
	}
	return rows.LedgerAfter(ctx, machine, after, w)
}

// LedgerPicked is the lines of pick alone, or the whole chain where the
// database reads no pick, which its reader picks from again.
func (r *ownRows) LedgerPicked(ctx context.Context, project, machine string, pick spec.LedgerPick, w io.Writer) error {
	rows, err := r.rows(ctx, project, false)
	if err != nil || rows == nil {
		return err
	}
	if p, ok := rows.(interface {
		LedgerPicked(ctx context.Context, machine string, pick spec.LedgerPick, w io.Writer) error
	}); ok {
		return p.LedgerPicked(ctx, machine, pick, w)
	}
	return rows.LedgerAfter(ctx, machine, 0, w)
}

// Between is project's events from from to to, of every kind.
func (r *ownRows) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	return r.OfKind(project, "", from, to)
}

// OfKind is project's events of kind from from to to, of every kind when "".
// Rows that can't be read are in Unread, never no events (R5).
func (r *ownRows) OfKind(project, kind string, from, to time.Time) (spec.SpoolRead, error) {
	ctx, cancel := context.WithTimeout(context.Background(), statusread.EngineDeadline) //nolint:forbidigo // go.concurrency.1: bounded; the EventSource port takes no context
	defer cancel()
	rows, err := r.rows(ctx, project, false)
	if err == nil && rows == nil {
		return spec.SpoolRead{}, nil
	}
	var got []spec.SpoolEvent
	if err == nil {
		got, err = rows.EventsOfKind(ctx, project, kind, from, to)
	}
	if err != nil {
		return spec.SpoolRead{Unread: []string{"skein-engine's event rows: " + err.Error()}}, nil
	}
	return spec.SpoolRead{Events: got}, nil
}

// wireSeams has this process's own code reach the ledger and the events of
// the fleets under state through r. Another state folder's are another
// Engine's, reached over its socket.
func wireSeams(r *ownRows, state string, say func(format string, a ...any)) {
	ledger.Use(&ledger.Engine{
		Records: func(at string) spec.LedgerRecorder {
			if at == state {
				return r
			}
			return engineclient.AtSocket(at)
		},
		Reads: func(at string) spec.EngineLedger {
			if at == state {
				return r
			}
			return engineclient.AtSocket(at)
		},
		Machine: event.LocalMachine,
		Lost:    func(line string) { say("%s", line) },
	})
	spec.RegisterEvents(func(at string) spec.EventSource {
		if at == state {
			return r
		}
		return statusread.Events{State: at, Deadline: elsewhereWait,
			Reads: func(s string) spec.EngineReads { return engineclient.AtSocket(s) }}
	})
}

// unwired is an error naming each seam this program needs and nothing
// wired: its callers drop the error a write through one gives, so the start
// is the one place it shows.
func unwired(state string) error {
	var missing []error
	if !ledger.Wired() {
		missing = append(missing, errors.New("the ledger is not wired"))
	}
	if ledger.KindOK == nil {
		missing = append(missing, errors.New("the ledger's kinds are not wired"))
	}
	if _, err := spec.WiredEvents(state); err != nil {
		missing = append(missing, err)
	}
	return errors.Join(missing...)
}
