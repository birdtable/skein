package process

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// noStream is the stream of a keeper handed none: it tells nobody.
type noStream struct{}

func (noStream) Moved(string, []spec.Moved) {}

func (noStream) Stop() {}

// Follow's channel carries nothing, and closes when ctx ends.
func (noStream) Follow(ctx context.Context, _ spec.StreamCursor) (<-chan spec.Moved, error) {
	moved := make(chan spec.Moved)
	context.AfterFunc(ctx, func() { close(moved) })
	return moved, nil
}

// An announcer is a fleet's database whose writer tells which tables each
// commit moved: the store's Writer.
type announcer interface {
	Announce(tell func(moved []spec.Moved))
}

// slowTeller is a fleet's database that says the transactions that held its
// writer long (store.Writer.TellSlow).
type slowTeller interface {
	TellSlow(tell func(what string, took time.Duration))
}

var _ spec.EngineStream = (*Fleets)(nil)

// Follow is spec.EngineStream's, over the owned fleets' commits.
func (f *Fleets) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	return f.stream.Follow(ctx, after)
}

// ReadingStale puts a read's finding that project's reading is stale on the
// stream, which the fleet's worker runs a round for.
func (f *Fleets) ReadingStale(project string) {
	f.stream.Moved(project, []spec.Moved{{Table: spec.MovedReading}})
}

// ownedNames is the fleets owned now, by name.
func (f *Fleets) ownedNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.owned))
	for name := range f.owned {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
