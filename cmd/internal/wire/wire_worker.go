package wire

// The Engine's host half: its list of fleets, which a person's command
// reaches through the Engine's door, and the bound on a fleet's rounds: one
// past [engine] round_limit writes every goroutine's stack to the Engine's log
// and ends that fleet's loop alone, which the Engine runs again; status reads
// when the last one finished.

import (
	"context"
	"os"
	"time"

	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

func wireWorker() {
	cmd.Engine = spec.Engine{List: doorList, Host: hosting.One, Hold: hosting.Hold, Room: hosting.Room}
	plan.RoundWatchdog = func(ctx context.Context, state, fleet string, limit time.Duration) func(string) func() {
		return worker.Rounds(ctx, state, fleet, limit, os.Stderr) //nolint:forbidigo // cli.errors.3: a hung round's stacks, written as it ends, to the Engine's log
	}
	statusread.Rounds = worker.LastRound
}

// doorList is the list of fleets the Engine of skein's state folder state
// keeps, through its door, recorded as every call to it is.
func doorList(state string) spec.FleetList { return appengine.DoorList(cmd.EngineDoor(state)) }
