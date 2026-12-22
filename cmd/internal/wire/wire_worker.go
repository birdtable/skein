package wire

// The Engine's host half: its list of fleets, which a person's command
// reaches through the Engine's door, and a worker per fleet, each a process of its own. A fleet's rounds are
// bounded: one past [engine] round_limit writes every goroutine's stack to
// the worker's log, its day log, and ends the worker, or in a program that runs
// the loops itself that fleet's loop alone, which the Engine runs again;
// status reads when the last one finished.

import (
	"context"
	"fmt"
	"os"
	"time"

	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

func wireWorker() {
	cmd.Engine = spec.Engine{List: doorList, Host: hosting.One, Hold: hosting.Hold, Room: hosting.Room}
	plan.RoundWatchdog = func(ctx context.Context, state, fleet string, limit time.Duration, profile string) func(string) func() {
		rounds := worker.Rounds(ctx, state, fleet, limit, os.Stderr) //nolint:forbidigo // cli.errors.3: a hung round's stacks, written as it ends, to the stream WatchLog takes into the worker's day log, or the Engine's own
		if program.Loops {
			return rounds // a profile is the whole process's, every fleet's rounds in it
		}
		return worker.Profiled(rounds, machine.Engine{WorkerProfile: profile}.WorkerProfileDir(os.Getenv(machine.WorkerProfileEnv)), time.Now, func(err error) { //nolint:forbidigo // a tuning knob of this wiring file alone, off when unset
			fmt.Fprintf(os.Stderr, "SKEIN_WORKER_PROFILE: %v\n", err) //nolint:forbidigo // cli.errors.3: into the worker's day log, as a hung round's stacks are
		})
	}
	statusread.Rounds = worker.LastRound
}

// doorList is the list of fleets the Engine of skein's state folder state
// keeps, through its door, recorded as every call to it is.
func doorList(state string) spec.FleetList { return appengine.DoorList(cmd.EngineDoor(state)) }
