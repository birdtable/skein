package watch

import (
	"iter"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// own is an agent's own of events, read in place: a round reads a day of
// them several times over, and a copy each time was most of what it
// allocated once an agent had restarted in the day. The rows are the kept
// window's, so nothing here changes one.
type own struct {
	agent  Agent
	events []spec.SpoolEvent
	run    bool // every one of events is the agent's own
}

// eventsOf is a's own of events: its session's where both name one, and
// those since its start where it has none. They are most often a run at the
// end of an agent's events, which is then read with no row asked again
// whose it is.
func eventsOf(a Agent, events []spec.SpoolEvent) *own {
	o := &own{agent: a, events: events}
	run := len(events)
	for run > 0 && o.has(&events[run-1]) {
		run--
	}
	for i := range run {
		if o.has(&events[i]) {
			return o
		}
	}
	o.events, o.run = events[run:], true
	return o
}

// has is whether e is the agent's own.
func (o *own) has(e *spec.SpoolEvent) bool {
	a := &o.agent
	return e.Agent == a.Name && (a.Session == "" || e.Session == "" || e.Session == a.Session) &&
		(a.Session != "" || a.Started.IsZero() || !e.TS.Before(a.Started))
}

// all are the agent's own, oldest first.
func (o *own) all() iter.Seq[*spec.SpoolEvent] {
	return func(yield func(*spec.SpoolEvent) bool) {
		for i := range o.events {
			if e := &o.events[i]; (o.run || o.has(e)) && !yield(e) {
				return
			}
		}
	}
}

// latest are the agent's own, newest first.
func (o *own) latest() iter.Seq[*spec.SpoolEvent] {
	return func(yield func(*spec.SpoolEvent) bool) {
		for i := len(o.events) - 1; i >= 0; i-- {
			if e := &o.events[i]; (o.run || o.has(e)) && !yield(e) {
				return
			}
		}
	}
}

// last is the agent's newest own event, nil for none.
func (o *own) last() *spec.SpoolEvent {
	for e := range o.latest() {
		return e
	}
	return nil
}
