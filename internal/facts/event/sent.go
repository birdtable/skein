package event

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sendWait is how long one event may take to reach events.
const sendWait = 250 * time.Millisecond

// Send gives e to events as its row, its data too large for a row as
// content, and holds it as unsent, data whole, only when the send fails or
// there are no events to send to, for skein-engine to take in. A send that
// fails is not an error. A forge call is a count that may be lost, and is
// not held.
func Send(ctx context.Context, events spec.EngineEvents, d paths.Dirs, e Event) error {
	e = unsent.Filled(e)
	row, payload, err := unsent.Content(e)
	if err != nil {
		return err
	}
	if events != nil {
		ctx, cancel := context.WithTimeout(ctx, sendWait)
		defer cancel()
		if events.PutEvent(ctx, row, payload) == nil {
			return nil
		}
	}
	if e.Kind == ForgeCall {
		return nil
	}
	_, err = unsent.Hold(d.State, e)
	return err
}
