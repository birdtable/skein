package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// launchCheck is plan.Deps.Running for this fleet (#3594, #3595): its homes'
// sessions through the build's session list, recorded, as the plan read
// them, and rt's own command lines.
func (fl *crew) launchCheck(ctx context.Context, rt spec.Runtime, name, dir, session string) (string, error) {
	list := func(ctx context.Context) spec.SessionListing {
		return spec.Wired.Runtime("").Sessions.List(ctx, liveness, fl.Homes)
	}
	return lifecycle.LaunchCheck(ctx, lifecycle.Launch{List: list, Alive: liveness, Runtime: rt, Name: name, Dir: dir, Session: session})
}
