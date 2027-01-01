package process

// The events whose rows were not written where they happened: the engine
// takes in those of each fleet Config.Unsent names, the fleet owned or not.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unsentAgain is how soon events that could not be taken in are tried again,
// and the most one write of them may take.
const unsentAgain = 2 * time.Second

// unsentMost is the longest between two looks: what a notice that was lost,
// or a folder no notice comes from, can delay an event by. One look lists
// each fleet's folder: 9 ms for six fleets on a loaded Windows PC, 0.015% of
// a core at one a minute.
const unsentMost = time.Minute

// takeIn has the unsent events given to their fleets' databases, now
// and each time c.UnsentMoved tells one was kept or a fleet's database is
// opened, until ctx ends; again after unsentAgain while some wait, and
// after unsentMost whatever was told. While some can't be taken in it says
// so once, and again only when the cause changes: how many wait, how old the
// oldest is, and that none is lost. When they are taken in after that it
// says so.
func (f *Fleets) takeIn(ctx context.Context, c Config) {
	if c.Unsent == nil || f.open == nil {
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
		if round.last != "" || round.left {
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
// said, which is also whether events were left waiting, and whether a fleet
// was left to a call under way.
type takeRound struct {
	last string
	left bool
}

// run is one round of takeIn.
func (r *takeRound) run(ctx context.Context, c Config, f *Fleets) {
	why := ""
	fleets, err := c.Unsent()
	errs := []error{err}
	r.left = false
	for _, fleet := range fleets {
		if f.takesItself(fleet) {
			r.left = true
			continue
		}
		errs = append(errs, f.takeLater(ctx, fleet))
	}
	if err := errors.Join(errs...); err != nil {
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
// once; one that can't be taken in is said by takeIn's loop. It waits for no
// other take-in: its writes end at their own time.
func (f *Fleets) TakeIn(ctx context.Context, fleet string) {
	_ = f.takeOf(ctx, fleet, false) //nolint:errcheck // said by takeIn's loop
}

// takeLater is a take-in of fleet's unsent events that no caller waits on,
// one at a time for a fleet: a notice of an event's file and the hook call
// that left it each start one at the same moment, and the second finds the
// files the first took in gone.
func (f *Fleets) takeLater(ctx context.Context, fleet string) error {
	f.soonMu.Lock()
	if f.turns == nil {
		f.turns = map[string]chan struct{}{}
	}
	turn := f.turns[fleet]
	if turn == nil {
		turn = make(chan struct{}, 1)
		f.turns[fleet] = turn
	}
	f.soonMu.Unlock()
	select {
	case turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-turn }()
	return f.takeOf(ctx, fleet, true)
}

// takeOf is one take-in of fleet's unsent events, below the writer's
// requests where later, no caller waiting on it.
func (f *Fleets) takeOf(ctx context.Context, fleet string, later bool) error {
	if f.takeFleet == nil {
		return nil
	}
	return f.takeFleet(fleet, func(puts []spec.EventPut) (int, error) { return f.putUnsent(ctx, puts, later) })
}

// putUnsent writes the rows of puts, one fleet's events in their order, and
// the content they name, in its database: below the writer's requests where
// later, else as requests, so a call that waits for one is not held while the
// writer has others. As many as the database takes together are one write. It
// answers how many are written, and why the next is not.
func (f *Fleets) putUnsent(ctx context.Context, puts []spec.EventPut, later bool) (int, error) {
	written := 0
	for written < len(puts) {
		n, err := f.putSome(ctx, puts[written:], later)
		if err != nil {
			return written, err
		}
		written += n
	}
	return written, nil
}

// putSome is putUnsent's one write: how many of puts, from the first, it was.
func (f *Fleets) putSome(ctx context.Context, puts []spec.EventPut, later bool) (int, error) {
	// A take-in is the Engine's own work, not a use of the fleet, so it never keeps its
	// database open.
	project := puts[0].Event.Project
	rows, err := f.Ledger(door.WithAsker(ctx, door.OwnWork), project, true)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(spec.WithKeptElsewhere(ctx), unsentAgain) // their files keep them until this answers
	defer cancel()
	if many, ok := rows.(eventsTogether); ok {
		if n := many.Together(puts); n > 1 {
			if later {
				return n, many.PutEventsLater(ctx, puts[:n])
			}
			return n, many.PutEvents(ctx, puts[:n])
		}
	}
	e, payload := puts[0].Event, puts[0].Payload
	if below, ok := rows.(eventsLater); ok && later {
		return 1, below.PutEventLater(ctx, e, payload)
	}
	record, ok := rows.(spec.EngineEvents)
	if !ok {
		return 0, fmt.Errorf("%s's database keeps no events", project)
	}
	return 1, record.PutEvent(ctx, e, payload)
}

// eventsLater is a database that writes an event below every request, as the
// intake does, for a take-in that is nobody's answer.
type eventsLater interface {
	PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error
}

// eventsTogether is a database that writes several events in one write, all
// of them or none: Together is how many of puts, from the first, it takes in
// one.
type eventsTogether interface {
	Together(puts []spec.EventPut) int
	PutEvents(ctx context.Context, puts []spec.EventPut) error
	PutEventsLater(ctx context.Context, puts []spec.EventPut) error
}

// plainCalls are a fleet's calls under way that keep their events unsent: how
// many, and when the latest began.
type plainCalls struct {
	n    int
	last time.Time
}

// answering is a call of fleet that keeps its events unsent, until it calls
// ended, which has them taken in. A notice of the first event's file comes
// while the call still writes the second: a take-in then would make two
// commits of the call's events, so the loop leaves them to the call.
func (f *Fleets) answering(ctx context.Context, fleet string) (ended func()) {
	f.soonMu.Lock()
	defer f.soonMu.Unlock()
	if f.plain == nil {
		f.plain = map[string]plainCalls{}
	}
	f.plain[fleet] = plainCalls{n: f.plain[fleet].n + 1, last: f.now()}
	return func() {
		f.soonMu.Lock()
		was := f.plain[fleet]
		was.n--
		if f.plain[fleet] = was; was.n == 0 {
			delete(f.plain, fleet)
		}
		f.soonMu.Unlock()
		f.takeSoon(ctx, fleet)
	}
}

// takesItself is whether a call under way takes in fleet's unsent events as
// it ends. One that began unsentAgain ago or longer is not waited for: it may
// hang, and the other events of the fleet wait on it no longer.
func (f *Fleets) takesItself(fleet string) bool {
	f.soonMu.Lock()
	defer f.soonMu.Unlock()
	calls, ok := f.plain[fleet]
	return ok && f.now().Sub(calls.last) < unsentAgain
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
			_ = f.takeLater(ctx, fleet) //nolint:errcheck // said by takeIn's loop
		}
	}()
}
