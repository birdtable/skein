package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// launchCheck is plan.Deps.Running for this fleet: its homes'
// sessions through the build's session list, recorded, as the plan read
// them, and rt's own command lines.
func (fl *crew) launchCheck(ctx context.Context, rt spec.Runtime, name, dir, session string) (string, error) {
	list := func(ctx context.Context) spec.SessionListing {
		return spec.Wired.Runtime("").Sessions.List(ctx, liveness, fl.Homes)
	}
	return lifecycle.LaunchCheck(ctx, lifecycle.Launch{List: list, Alive: liveness, Runtime: rt, Name: name, Dir: dir, Session: session})
}

// seats is plan.Deps.Seats for this fleet: the project's room read again
// from its launcher as a start launches, against the plan's own cap, share
// and kinds' max (loop.Crew.Seats). It decides the launch, whatever world
// the plan was made from (R4).
func (fl *crew) seats() func(ctx context.Context, a plan.Agent, act plan.Action) error {
	return fl.Seats(fl.guards())
}
