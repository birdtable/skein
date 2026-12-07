package hook

// The events of a question another process answers are rows too: skein-engine
// records each one in the spool, as the hook does, and in the asked fleet's
// database.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// rowWait is how long one event's row may take to be written.
const rowWait = 2 * time.Second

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
