package cmd

// What this machine was given, sent by the Engine's worker each round: on
// one machine, the effective config of each agent the round read and the
// fleet's limits. Nothing here gives leases, approvals or scopes, which are
// left as they are. A send that fails is said, and the round goes on (R9).

import (
	"context"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineGiven is the client of the given copies of skein-engine's socket
// in a state folder: nil sends none, as in a test that sets none.
var EngineGiven func(state string) spec.GivenCopies //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// givenAfter sends the round's configurations of c's agents, each with the
// version versions gives it, kept across rounds so a runtime is probed once.
func givenAfter(ctx context.Context, versions *lifecycle.Recorder) func(c *crew) {
	var told ui.Told
	return func(c *crew) {
		if EngineGiven != nil {
			told.Tell(con.Info, sendGiven(ctx, c, versions, EngineGiven(c.Dirs.State)),
				"the Engine was not sent the round's configurations, which the next round sends again: %s", "the Engine is sent the configurations again")
		}
	}
}

// sendGiven puts the effective config of each of c's agents and its limits
// to copies: all of them or none, replacing what the fleet held of each.
func sendGiven(ctx context.Context, c *crew, versions *lifecycle.Recorder, copies spec.GivenCopies) error {
	at := c.Now()
	rows, err := versions.GivenAll(loop.Configs(c.Agents), at) //nolint:contextcheck // a runtime's probe bounds itself, as Record's does
	if err != nil {
		return err
	}
	return copies.PutGiven(ctx, c.Roster.Project, agentrows.Machine(), spec.Given{Config: rows, Limits: loop.Limits(c.Roster, machineOf(c.Tree.Machine).Cap, at)})
}
