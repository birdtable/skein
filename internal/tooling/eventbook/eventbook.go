// Package eventbook is the events a test keeps in memory under each state
// folder, read as the build's event source, as skein-engine's rows are read
// in the binary: a test that sends an event and reads it back needs no
// Engine and writes no file.
package eventbook

import (
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Book is the events kept under each state folder. Its zero value is
// empty and ready.
type Book struct {
	mu sync.Mutex
	by map[string][]spec.SpoolEvent
}

// Append keeps e under d's state folder, filled as a sent event is: v, id,
// ts and machine where e left them unset.
func (b *Book) Append(d paths.Dirs, e spec.SpoolEvent) error {
	held, err := event.Held(e)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.by == nil {
		b.by = map[string][]spec.SpoolEvent{}
	}
	b.by[d.State] = append(b.by[d.State], held)
	return nil
}

// Source is the events kept under the state folder state, as an event
// source.
func (b *Book) Source(state string) spec.EventSource { return source{b: b, state: state} }

// Register wires b as the build's event source and returns what puts back
// the source wired before.
func (b *Book) Register() (restore func()) { return spec.RegisterEvents(b.Source) }

// source is a Book's events under one state folder.
type source struct {
	b     *Book
	state string
}

// Between is the events of project kept under the state folder from from to
// to, inclusive, oldest first.
func (s source) Between(project string, from, to time.Time) (spec.SpoolRead, error) {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	var r spec.SpoolRead
	for _, e := range s.b.by[s.state] {
		if e.Project == project && !e.TS.Before(from) && !e.TS.After(to) {
			r.Events = append(r.Events, e)
		}
	}
	slices.SortStableFunc(r.Events, func(a, b spec.SpoolEvent) int { return a.TS.Compare(b.TS) })
	return r, nil
}
