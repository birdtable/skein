package cmd

// What this machine was given, sent by the Engine's worker each round: on
// one machine, the effective config of each agent the round read and the
// fleet's limits. Nothing here gives leases, approvals or scopes, which are
// left as they are. A send that fails is said, and the round goes on (R9).

import (
	"context"
	"reflect"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineGiven is the client of the given copies of skein-engine's socket
// in a state folder: nil sends none, as in a test that sets none.
var EngineGiven func(state string) spec.GivenCopies //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// givenAgain is how long what the Engine was sent stands for it while nothing
// changes: a database restored under the loop has it again within this.
const givenAgain = time.Hour

// lastGiven is what the Engine last took from a fleet's loop, and when.
type lastGiven struct {
	project string
	configs []roster.Effective
	limits  []spec.GivenLimit
	at      time.Time
}

// stands is whether now, the round's, is what the Engine has: the same
// configurations and limits, sent less than givenAgain ago.
func (g lastGiven) stands(now lastGiven) bool {
	return !g.at.IsZero() && now.at.Sub(g.at) < givenAgain && g.project == now.project &&
		reflect.DeepEqual(g.limits, now.limits) && reflect.DeepEqual(g.configs, now.configs)
}

// givenAfter sends the round's configurations of c's agents, each with the
// version versions gives it, kept across rounds so a runtime is probed once.
// A round that has what the Engine took last sends nothing: with long deny
// lists the whole send was most of what a round allocated.
func givenAfter(ctx context.Context, versions *lifecycle.Recorder) func(c *crew) {
	var told ui.Told
	var last lastGiven
	return func(c *crew) {
		if EngineGiven == nil {
			return
		}
		now := lastGiven{project: c.Roster.Project, configs: loop.Configs(c.Agents), limits: loop.Limits(c.Roster, machineOf(c.Tree.Machine).Cap, time.Time{}), at: c.Now()}
		if last.stands(now) {
			return
		}
		err := sendGiven(ctx, c, versions, EngineGiven(c.Dirs.State))
		if err == nil {
			last = now
		}
		told.Tell(c.out(), err, "the Engine was not sent the round's configurations, which the next round sends again: %s", "the Engine is sent the configurations again")
	}
}

// sendGiven puts the effective config of each of c's agents and its limits
// to copies: all of them or none, replacing what the fleet held of each.
func sendGiven(ctx context.Context, c *crew, versions *lifecycle.Recorder, copies spec.GivenCopies) error {
	at := c.Now()
	rows, err := versions.GivenAll(ctx, loop.Configs(c.Agents), at)
	if err != nil {
		return err
	}
	return copies.PutGiven(ctx, c.Roster.Project, agentrows.Machine(), spec.Given{Config: rows, Limits: loop.Limits(c.Roster, machineOf(c.Tree.Machine).Cap, at)})
}
