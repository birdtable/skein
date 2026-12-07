package spool

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sendWait is how long one event may take to reach events.
const sendWait = 250 * time.Millisecond

// AppendSent is AppendContext of e, and the same event, as its line holds
// it, given to events as well. The line comes first, and a send that fails
// is not the append's failure. A nil events only appends.
//
// The event is held as unsent from before the send until its row is written,
// so a lost send leaves it for skein-engine. A forge call is a count that may
// be lost, and is not held.
func AppendSent(ctx context.Context, events spec.EngineEvents, d paths.Dirs, e Event) error {
	if events == nil {
		return AppendContext(ctx, d, e)
	}
	held, err := Held(e)
	if err != nil {
		return AppendContext(ctx, d, e)
	}
	if err := AppendContext(ctx, d, held); err != nil {
		return err
	}
	sent := func() {}
	if held.Kind != ForgeCall {
		sent, _ = unsent.Hold(d.State, held) //nolint:errcheck // R9: a record fails open, and the line is written
	}
	ctx, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	if events.PutEvent(ctx, held, nil) == nil {
		sent()
	}
	return nil
}
