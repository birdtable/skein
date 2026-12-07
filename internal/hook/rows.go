package hook

// A recorded event is a row too: it goes to the spool and to the fleet's
// database. skein-engine writes the rows of a question it answers itself, and
// a hook sends the engine the rows of what it records. A session's start never
// asks it, so as not to hold its brief: the entry beside it sends its row.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// rowWait is how long one event's row may take to be written.
const rowWait = 2 * time.Second

// errSkipped is an event not sent, the run's allowance being spent.
var errSkipped = errors.New("the event was not sent")

// rowsAllowance is all the time one run of a hook gives to sending rows. A
// var so a test can move it.
var rowsAllowance = 250 * time.Millisecond //nolint:gochecknoglobals // a test moves it

// sendsRows is d with the events it records sent to its engine as well,
// where that takes events and skein started the session. The sends share
// rowsAllowance, and one that fails, but for a row the engine refuses, ends
// them: each one not sent keeps its unsent file.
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

// sendsStart sends the engine the row of the session's start, where it takes
// events. A send that fails keeps the start's unsent file.
func (d Deps) sendsStart(in spec.Event) {
	events, ok := d.Engine.(spec.EngineEvents)
	if !ok {
		return
	}
	e, err := spool.Held(hooks.StartEvent(in, d.Deps))
	if err != nil {
		return
	}
	sent, _ := hooks.HoldUnsent(d.Dirs.State, e) //nolint:errcheck // fails open (R9): the line is in the spool
	ctx, cancel := context.WithTimeout(d.ctx(), rowWait)
	defer cancel()
	if events.PutEvent(ctx, e, nil) == nil {
		sent()
	}
}

// RecordsInto is d with each event it records given to put as well, the
// same event as the spool's line, id and all. put runs under ctx's values
// and not its end, so the event of a question given up on is still kept. An
// event the spool refuses is not put. Each has an unsent file from before it
// is put until put has written it.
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
		sent, herr := hooks.HoldUnsent(dirs.State, held)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rowWait)
		defer cancel()
		switch err := put(ctx, held, nil); {
		case err == nil:
			sent()
			return nil
		case errors.Is(err, errSkipped):
			return herr
		default:
			return errors.Join(err, herr)
		}
	}
	return d
}
