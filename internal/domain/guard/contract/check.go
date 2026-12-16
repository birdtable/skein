package contract

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/seam"
)

// Registry is the guards a start is asked of, in order: domain/guard
// registers them and the planner asks them, so the planner imports no guard.
type Registry = seam.Registry[Guard]

// Check asks every guard in r, in order, and returns every verdict and the
// first refusal's. Each is asked even after one refuses, so the plan says
// everything that holds the start back at once. With the trace on, each
// guard's ask is a line, "trace guard <name> <agent> <elapsed>".
func Check(ctx context.Context, r *Registry, s Start) (first *Verdict, all []Verdict) {
	for _, g := range r.All() {
		end := runcost.Trace("guard " + g.Name() + " " + s.Agent)
		v := g.Check(ctx, s)
		end()
		v.Guard = g.Name()
		all = append(all, v)
	}
	for i := range all {
		if all[i].Refused {
			return &all[i], all
		}
	}
	return nil, all
}
