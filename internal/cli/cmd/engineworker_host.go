package cmd

// The Host's loop in the Engine's worker: each start, sleep and park of the
// round's plan, which on one machine is what this machine was given, goes
// through the Host, which cmd/skein wires as Engine.Host.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// hosted is d with its starts, sleeps and parks taken by loop, in the
// Engine's worker; any other round's d is left as it is.
func hosted(loop spec.HostLoop, fl *crew, d plan.Deps) plan.Deps {
	if fl.Rows == nil || loop == nil {
		return d
	}
	observed := fl.World.Observed
	d.Host = func(ctx context.Context, a spec.HostAction, carry func(context.Context) (string, error)) (string, error) {
		return loop(ctx, roundHands{observed, carry}, a)
	}
	return d
}

// roundHands is spec.HostHands over a round: what runs here as the round
// observed it, and the one action's own carrying out.
type roundHands struct {
	observed map[string]plan.Observed
	carry    func(context.Context) (string, error)
}

// Running is each agent whose session is live here; a dead one the
// launcher still holds is not, so its restart is carried out.
func (h roundHands) Running(context.Context) (map[string]bool, error) {
	runs := map[string]bool{}
	for name, o := range h.observed {
		runs[name] = o.Held && !o.Dead
	}
	return runs, nil
}

// Carry is spec.HostHands'.
func (h roundHands) Carry(ctx context.Context, _ spec.HostAction) (string, error) {
	return h.carry(ctx)
}
