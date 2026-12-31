package process

// The events whose rows were not written where they happened: the engine
// takes in each one Config.TakeIn gives, the fleet owned or not.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unsentAgain is how soon events that could not be taken in are tried again,
// and the most one event's write may take.
const unsentAgain = 2 * time.Second

// unsentMost is the longest between two looks: what a notice that was lost,
// or a folder no notice comes from, can delay an event by. One look lists
// each fleet's folder: 9 ms for six fleets on a loaded Windows PC, 0.015% of
// a core at one a minute.
const unsentMost = time.Minute

// takeIn has c.TakeIn give the unsent events to their fleets' databases, now
// and each time c.UnsentMoved tells one was kept or a fleet's database is
// opened, until ctx ends; again after unsentAgain while some wait, and
// after unsentMost whatever was told. While some can't be taken in it says
// so once, and again only when the cause changes: how many wait, how old the
// oldest is, and that none is lost. When they are taken in after that it
// says so.
func (f *Fleets) takeIn(ctx context.Context, c Config) {
	if c.TakeIn == nil || f.open == nil {
		return
	}
	var round takeRound
	for {
		var moved <-chan struct{}
		if c.UnsentMoved != nil { // before the look, so one kept after it is told
			moved = c.UnsentMoved(slices.Sorted(maps.Keys(f.databases())))
		}
		round.run(ctx, c, f)
		next := unsentMost
		if round.last != "" {
			next = unsentAgain
		}
		select {
		case <-ctx.Done():
			return
		case <-moved:
		case <-f.fresh:
		case <-time.After(next):
		}
	}
}

// takeRound is what the loop remembers between rounds: the cause it last
// said, which is also whether events were left waiting.
type takeRound struct{ last string }

// run is one round of takeIn.
func (r *takeRound) run(ctx context.Context, c Config, f *Fleets) {
	why := ""
	if err := c.TakeIn(func(e spec.SpoolEvent, payload []byte) error { return f.putUnsent(ctx, e, payload, true) }); err != nil {
		why = err.Error()
	}
	say := said(c.Say)
	switch {
	case why != "" && why != r.last:
		say("events with no row wait to be taken in, %s; none is lost, each is tried again every %s: %s", waiting(c, time.Now()), unsentAgain, why)
	case why == "" && r.last != "":
		say("the events with no row that waited are taken in")
	}
	r.last = why
}

// waiting says how many events wait and how old the oldest is, or that it
// could not be read.
func waiting(c Config, now time.Time) string {
	if c.Waiting == nil {
		return "how many is not read"
	}
	n, oldest, err := c.Waiting()
	if err != nil {
		return "how many is not read: " + err.Error()
	}
	if n == 0 {
		return "none is left on disk now"
	}
	return fmt.Sprintf("%d on disk, the oldest kept %s ago", n, now.Sub(oldest).Round(time.Second))
}

// TakeIn is door.Keeper's: what fleet's hooks kept unsent taken in now, by
// the one writer that takes in every event, so taking one in twice keeps it
// once; one that can't be taken in is said by takeIn's loop.
func (f *Fleets) TakeIn(ctx context.Context, fleet string) { f.takeOf(ctx, fleet, false) }

// takeOf is one take-in of fleet's unsent events, below the writer's
// requests where later, no caller waiting on it.
func (f *Fleets) takeOf(ctx context.Context, fleet string, later bool) {
	if f.takeFleet == nil {
		return
	}
	_ = f.takeFleet(fleet, func(e spec.SpoolEvent, payload []byte) error { //nolint:errcheck // said by takeIn's loop
		return f.putUnsent(ctx, e, payload, later)
	})
}

// putUnsent writes e's row, and the content it names, in its fleet's
// database: below the writer's requests where later, else as one, so a
// call that waits for it is not held while the writer has others. A notice of
// e's file and the hook call that left it each start a take-in at the same
// moment: both wait on the one write. A call that waits makes its own, which
// ends at its own time and no other's.
func (f *Fleets) putUnsent(ctx context.Context, e spec.SpoolEvent, payload []byte, later bool) error {
	if !later {
		return f.putOnce(ctx, e, payload, false)
	}
	_, err, _ := f.puts.Do(fmt.Sprintf("%q %q", e.Project, e.ID), func() (any, error) {
		return nil, f.putOnce(ctx, e, payload, true)
	})
	return err
}

// putOnce is putUnsent's one write.
func (f *Fleets) putOnce(ctx context.Context, e spec.SpoolEvent, payload []byte, later bool) error {
	// A take-in is the Engine's own work, not a use of the fleet, so it never keeps its
	// database open.
	rows, err := f.Ledger(door.WithAsker(ctx, door.OwnWork), e.Project, true)
	if err != nil {
		return err
	}
	record, ok := rows.(spec.EngineEvents)
	if !ok {
		return fmt.Errorf("%s's database keeps no events", e.Project)
	}
	ctx, cancel := context.WithTimeout(spec.WithKeptElsewhere(ctx), unsentAgain) // its file keeps it until this answers
	defer cancel()
	if below, ok := rows.(eventsLater); ok && later {
		return below.PutEventLater(ctx, e, payload)
	}
	return record.PutEvent(ctx, e, payload)
}

// eventsLater is a database that writes an event below every request, as the
// intake does, for a take-in that is nobody's answer.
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
			f.takeOf(ctx, fleet, true)
		}
	}()
}
