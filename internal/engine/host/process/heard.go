package process

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hearing hears skein-database's stream until ctx ends. One that can't be read
// is said once, and asked for again each Tick.
func (f *Fleets) hearing(ctx context.Context, c Config) {
	told := newTeller(f, c, f.now)
	for {
		err := c.Moves(ctx, f.streamed, f.heard)
		if ctx.Err() != nil {
			return
		}
		told.failed("the databases' stream is not read, so what this engine holds of them may be old", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(cmp.Or(max(c.Tick, 0), time.Minute)):
		}
	}
}

// streamed is what is read again as the stream opens: the machine's database,
// and each fleet's that is owned or open.
func (f *Fleets) streamed() []string {
	names := append([]string{""}, f.ownedNames()...)
	for name := range f.databases() {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// A keeping is a database that holds what it read until a commit moves it.
type keeping interface{ Moved(moved []spec.Moved) }

// heard is what the engine does with one move of skein-database's stream, of
// any of its databases: the one place that hears them. Where all of a database
// is to be read again, replaced does it all. Otherwise what was kept of it goes
// first, so whoever is told next reads the rows there are. No lock of f's is
// held.
func (f *Fleets) heard(m spec.Moved) {
	if m.Table == "" {
		f.replaced(m.Project, m.What != spec.MovedReplaced)
		return
	}
	if m.Project == "" {
		return // the machine's: the Engine's own writes alone move what is held of it
	}
	moved := []spec.Moved{m}
	f.mu.Lock()
	db := any(f.dbs[m.Project])
	f.mu.Unlock()
	if k, ok := db.(keeping); ok {
		k.Moved(moved)
	}
	moved[0].By = spec.SentWrite{} // the database's word to the Engine, not the Engine's to its readers
	f.stream.Moved(m.Project, moved)
	if m.Table == spec.MovedHostTimers {
		f.timersMoved()
	}
}
