package hook

// A recorded event is a row too: it goes to the spool and to the fleet's
// database. skein-engine writes the rows of a question it answers itself, and
// a hook sends the engine the rows of what it records, but for a session's
// start, which never asks it: its line is in the spool alone.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// rowWait is how long one event's row may take to be written.
const rowWait = 2 * time.Second

// rowsAllowance is all the time one run of a hook gives to sending rows. A
// var so a test can move it.
var rowsAllowance = 250 * time.Millisecond //nolint:gochecknoglobals // a test moves it

// sendsRows is d with the events it records sent to its engine as well,
// where that takes events and skein started the session. The sends share
// rowsAllowance, and one that fails, but for a row the engine refuses, ends
// them: the lines are in the spool either way.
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
			return nil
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

// RecordsInto is d with each event it records given to put as well, the
// same event as the spool's line, id and all. put runs under ctx's values
// and not its end, so the event of a question given up on is still kept. An
// event the spool refuses is not put, and one put refuses has its line.
func (d Deps) RecordsInto(ctx context.Context, put func(context.Context, spec.SpoolEvent, []byte) error) Deps {
	record := d.Record
	if record == nil || put == nil {
		return d
	}
	d.Record = func(dirs paths.Dirs, e spool.Event) error {
		held, err := spool.Held(e)
		if err != nil {
			return record(dirs, e)
		}
		if err := record(dirs, held); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rowWait)
		defer cancel()
		return put(ctx, held, nil)
	}
	return d
}
