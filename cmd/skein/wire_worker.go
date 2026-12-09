package main

// The Engine's host half: its list of fleets in skein's state folder, and
// a worker per fleet, each a process of its own. A fleet's rounds are
// bounded: one past [engine] round_limit writes every goroutine's stack to
// the worker's log, its day log, and ends the worker, which the Engine runs
// again; status reads when the last one finished (#4695).

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/hosting"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	cmd.Engine = spec.Engine{List: worker.At, Host: hosting.One, Hold: hosting.Hold, Room: hosting.Room}
	plan.RoundWatchdog = func(state, fleet string, limit time.Duration) func(string) func() {
		return worker.Rounds(state, fleet, limit, os.Stderr) //nolint:forbidigo // cli.errors.3: a hung round's stacks, written as it ends, to the stream WatchLog takes into the worker's day log
	}
	statusread.Rounds = worker.LastRound
}
