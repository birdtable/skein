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

// Keep holds e as an event with no row yet, as its row will hold it, for
// skein-engine to take in (facts/unsent). An event of no project has no rows,
// and is not held.
func Keep(d paths.Dirs, e Event) error {
	held, err := Held(e)
	if err != nil {
		return err
	}
	_, err = unsent.Hold(d.State, held)
	return err
}

// Send gives e to events, and holds it as unsent from before the send until
// its row is written, so a lost send, or no events to send to, leaves it for
// skein-engine. A send that fails is not an error. A forge call is a count
// that may be lost, and is not held.
func Send(ctx context.Context, events spec.EngineEvents, d paths.Dirs, e Event) error {
	held, err := Held(e)
	if err != nil {
		return err
	}
	sent, kept := func() {}, error(nil)
	if held.Kind != ForgeCall {
		sent, kept = unsent.Hold(d.State, held)
	}
	if events == nil {
		return kept
	}
	ctx, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	if events.PutEvent(ctx, held, nil) == nil {
		sent()
		return nil
	}
	return kept
}
