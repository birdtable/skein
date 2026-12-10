package process

// The events whose rows were not written where they happened: the engine
// takes in each one Config.TakeIn gives, the fleet owned or not.

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// unsentEvery is how often the unsent events are looked for.
const unsentEvery = 2 * time.Second

// takeIn has c.TakeIn give the unsent events to their fleets' databases, now
// and every unsentEvery until ctx ends. What can't be taken in is said
// once, and again only when it changes.
func (f *Fleets) takeIn(ctx context.Context, c Config) {
	if c.TakeIn == nil || f.open == nil {
		return
	}
	tick := time.NewTicker(unsentEvery)
	defer tick.Stop()
	last := ""
	for {
		why := ""
		if err := c.TakeIn(func(e spec.SpoolEvent, payload []byte) error { return f.putUnsent(ctx, e, payload) }); err != nil {
			why = err.Error()
		}
		if why != "" && why != last {
			said(c.Say)("an event with no row could not be taken in: %s", why)
		}
		last = why
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// TakeIn is door.Keeper's: what fleet's hooks kept unsent taken in now, by
// the one writer that takes in every event, so taking one in twice keeps it
// once; one that can't be taken in is said by takeIn's loop.
func (f *Fleets) TakeIn(ctx context.Context, fleet string) {
	if f.takeFleet == nil {
		return
	}
	_ = f.takeFleet(fleet, func(e spec.SpoolEvent, payload []byte) error { //nolint:errcheck // said by takeIn's loop, every unsentEvery
		return f.putUnsent(ctx, e, payload)
	})
}

// putUnsent writes e's row, and the content it names, in its fleet's
// database.
func (f *Fleets) putUnsent(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	rows, err := f.Ledger(e.Project, true)
	if err != nil {
		return err
	}
	record, ok := rows.(spec.EngineEvents)
	if !ok {
		return fmt.Errorf("%s's database keeps no events", e.Project)
	}
	ctx, cancel := context.WithTimeout(ctx, unsentEvery)
	defer cancel()
	if later, ok := rows.(eventsLater); ok {
		return later.PutEventLater(ctx, e, payload)
	}
	return record.PutEvent(ctx, e, payload)
}

// eventsLater is a database that writes an event below every request, as the
// intake does: a take-in is nobody's answer, and waits for none.
type eventsLater interface {
	PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error
}

// takeSoon takes in fleet's unsent events in the background, one pass at a
// time for a fleet: a call while a pass runs asks for one more after it.
func (f *Fleets) takeSoon(ctx context.Context, fleet string) {
	f.soonMu.Lock()
	if f.soon == nil {
		f.soon = map[string]bool{}
	}
	_, running := f.soon[fleet]
	f.soon[fleet] = true // one more pass is wanted
	f.soonMu.Unlock()
	if running {
		return
	}
	ctx = context.WithoutCancel(ctx) // the pass outlives the answer
	go func() {
		for {
			f.soonMu.Lock()
			if !f.soon[fleet] {
				delete(f.soon, fleet)
				f.soonMu.Unlock()
				return
			}
			f.soon[fleet] = false
			f.soonMu.Unlock()
			f.TakeIn(ctx, fleet)
		}
	}()
}
