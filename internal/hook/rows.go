package hook

// A recorded event is a row of the fleet's database. skein-engine writes the
// rows of a question it answers itself, and a hook sends the engine the rows
// of what it records. Only a row whose send fails or is skipped is kept, as an
// unsent file, which the engine takes in: while one is there its session's
// rows are not read as its state. A session's start
// never asks the engine, so as not to hold its brief: it is kept as unsent.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// rowWait is how long one event's row may take to be written.
const rowWait = 2 * time.Second

// errSkipped is an event not sent, the run's allowance being spent.
var errSkipped = errors.New("the event was not sent")

// ErrLater is what a put gives for an event whose row waits: it is kept as
// an unsent file, as one not sent is, for the engine to take in.
var ErrLater = errSkipped

// rowsAllowance is all the time one run of a hook gives to sending rows. A
// var so a test can move it.
var rowsAllowance = 250 * time.Millisecond //nolint:gochecknoglobals // a test moves it

// sendsRows is d with the events it records sent to its engine as well,
// where that takes events and skein started the session. The sends share
// rowsAllowance, and one that fails, but for a row the engine refuses, ends
// them: each one not sent is kept as an unsent file.
func (d Deps) sendsRows() Deps {
	events, ok := d.Engine.(spec.EngineEvents)
	if !ok || !d.Env.Skein() {
		return d
	}
	var mu sync.Mutex
	left := rowsAllowance
	d = d.RecordsInto(d.ctx(), func(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
		mu.Lock()
		defer mu.Unlock()
		if left <= 0 {
			return errSkipped
		}
		ctx, cancel := context.WithTimeout(ctx, left)
		defer cancel()
		began := time.Now()
		err := events.PutEvent(ctx, e, payload)
		left -= time.Since(began)
		if err != nil && !errors.Is(err, spec.ErrRefusedRow) {
			left = 0
		}
		return err
	})
	if d.Says != nil {
		d = d.Told(d.Says)
	}
	return d
}

// RecordsInto is d with each event it records put by put, the event filled
// with its ids and its data too large for a row given as content, the same
// event, id and all, the record keeps. put runs under ctx's values and not
// its end, so the event of a question given up on is still sent. Only an
// event put fails to write is given to the record, which keeps it unsent.
func (d Deps) RecordsInto(ctx context.Context, put func(context.Context, spec.SpoolEvent, []byte) error) Deps {
	record := d.Record
	if record == nil || put == nil {
		return d
	}
	d.Record = func(dirs paths.Dirs, e spec.SpoolEvent) error {
		e = hooks.Filled(e)
		row, payload, err := hooks.Content(e)
		if err != nil {
			return errors.Join(err, record(dirs, e))
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rowWait)
		defer cancel()
		switch err := put(ctx, row, payload); {
		case err == nil:
			return nil
		case errors.Is(err, errSkipped):
			return record(dirs, e)
		default:
			return errors.Join(err, record(dirs, e))
		}
	}
	return d
}
