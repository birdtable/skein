package process

import (
	"context"
	"slices"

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

// A confirmer is a database that says the name of each write of the Engine's
// it confirmed, before the write's caller is answered.
type confirmer interface {
	Confirmed(tell func(write string))
}

// A replaceable is a database that says when an answer first came of another
// copy of it than the one read before: a restore replaced it. It refuses until
// it is reopened (reopener).
type replaceable interface {
	OnReplaced(tell func())
}

// tellsReplaced has db say so to f, project's database, the machine's for "".
func (f *Fleets) tellsReplaced(project string, db any) {
	if r, ok := db.(replaceable); ok {
		r.OnReplaced(func() { f.replaced(project, false) })
	}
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
