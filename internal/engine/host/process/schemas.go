package process

import (
	"context"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DatabaseSchemas is each database's layout as it is held now, the
// machine's first and then each fleet's by name: door's Keeper. A database
// that is not open is said to be so and is not opened for it, so the read
// is no use of a quiet fleet (idle.go), and none closes under it.
func (f *Fleets) DatabaseSchemas(ctx context.Context) ([]spec.HeldSchema, error) {
	out := []spec.HeldSchema{{Database: "machine"}}
	f.WhileOpen(func(held []spec.HeldDatabase) {
		by := map[string]spec.HeldSchema{}
		for _, h := range held {
			if h.Fleet == "" {
				out[0] = schemaOf(ctx, h)
				continue
			}
			by[h.Fleet] = schemaOf(ctx, h)
		}
		for name, why := range f.shutFleets() {
			if _, ok := by[name]; !ok {
				by[name] = spec.HeldSchema{Database: "fleet-" + name, Unread: why}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(by)) {
			out = append(out, by[name])
		}
	})
	return out, nil
}

// schemaOf is the open database h's layout, or why it could not be read.
func schemaOf(ctx context.Context, h spec.HeldDatabase) spec.HeldSchema {
	s := spec.HeldSchema{Database: h.Name, Open: true}
	db, ok := h.DB.(spec.DatabaseSchemaReader)
	if !ok {
		s.Unread = "this database does not say its record's version"
		return s
	}
	var err error
	if s.Schema, err = db.DatabaseSchema(ctx); err != nil {
		s.Schema, s.Unread = spec.DatabaseSchema{}, err.Error()
	}
	return s
}

// shutFleets is each fleet owned, or on the list and refused, whose
// database is not open, and why it was refused, where it was.
func (f *Fleets) shutFleets() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for name := range f.owned {
		if _, open := f.dbs[name]; !open {
			out[name] = ""
		}
	}
	for name, u := range f.refused {
		if _, open := f.dbs[name]; !open {
			out[name] = u.why
		}
	}
	return out
}
