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
	"github.com/birdtable/skein/internal/engine/host/process"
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
type ownRows struct {
	of     atomic.Pointer[rowsOf]
	takeIn atomic.Pointer[func(context.Context, string)]
	owns   atomic.Pointer[func(context.Context, string) (door.Rows, error)]
	kept   atomic.Pointer[process.Machine]
	inside atomic.Pointer[door.Inside]
}

// hand gives r the way to the fleets' rows.
func (r *ownRows) hand(of rowsOf) { r.of.Store(&of) }

// handTakeIn gives r the take-in of a fleet's unsent events.
func (r *ownRows) handTakeIn(takeIn func(context.Context, string)) { r.takeIn.Store(&takeIn) }

// taken takes in what fleet's hooks kept unsent, where it was handed over.
func (r *ownRows) taken(ctx context.Context, fleet string) {
	if take := r.takeIn.Load(); take != nil {
		(*take)(ctx, fleet)
	}
}

// rows is fleet's rows; before they are handed over the Engine is not up yet.
func (r *ownRows) rows(ctx context.Context, fleet string, write bool) (door.Rows, error) {
	of := r.of.Load()
	if of == nil {
		return nil, fmt.Errorf("%s's rows are not open yet: %w", fleet, spec.ErrEngineDown)
	}
	return (*of)(ctx, fleet, write)
}

var (
	_ spec.LedgerRecorder   = (*ownRows)(nil)
	_ spec.EngineLedger     = (*ownRows)(nil)
	_ spec.EnginePicker     = (*ownRows)(nil)
	_ spec.EventSource      = (*ownRows)(nil)
	_ statusread.WindowRows = (*ownRows)(nil) // a round's window is kept, not read again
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

// EventsEach hands each the events of kind of project from from to to, a page
// at a time, oldest first.
func (r *ownRows) EventsEach(ctx context.Context, project, kind string, from, to time.Time, each func(page []spec.SpoolEvent) error) error {
	rows, err := r.rows(ctx, project, false)
	if err != nil || rows == nil {
		return err
	}
	return pagesPast(nil, func(after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
		return rows.EventPage(ctx, project, kind, from, to, after)
	}, each)
}

// EventsAfter is project's events of kind from from to to past after, and how
// many it holds from from to after. They are counted once the rows past it are
// read, so one that lands behind after meanwhile is in the count; counted is
// false where the database counts none.
func (r *ownRows) EventsAfter(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (past []spec.SpoolEvent, held int, counted bool, err error) {
	rows, err := r.rows(ctx, project, false)
	if err != nil || rows == nil {
		return nil, 0, err == nil, err
	}
	counts, ok := rows.(interface {
		EventsHeld(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (int, error)
	})
	if !ok {
		return nil, 0, false, nil
	}
	err = pagesPast(&after, func(after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
		return rows.EventPage(ctx, project, kind, from, to, after)
	}, func(page []spec.SpoolEvent) error {
		past = append(past, page...)
		return nil
	})
	if err != nil {
		return nil, 0, false, err
	}
	held, err = counts.EventsHeld(ctx, project, kind, from, to, after)
	return past, held, err == nil, err
}

// pagesPast hands each every page read gives past after, from the first
// where it is nil.
func pagesPast(after *spec.EventCursor, read func(after *spec.EventCursor) ([]spec.SpoolEvent, bool, error), each func(page []spec.SpoolEvent) error) error {
	for {
		page, more, err := read(after)
		if err != nil {
			return err
		}
		if err := each(page); err != nil || !more {
			return err
		}
		last := page[len(page)-1]
		after = &spec.EventCursor{At: last.TS, ID: last.ID}
	}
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
		missing = append(missing, errors.New("the history is not wired"))
	}
	if ledger.KindOK == nil {
		missing = append(missing, errors.New("the history's kinds are not wired"))
	}
	if _, err := spec.WiredEvents(state); err != nil {
		missing = append(missing, err)
	}
	return errors.Join(missing...)
}
