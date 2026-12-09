package main

// A fleet's rounds, bounded: one past [engine] round_limit writes every
// goroutine's stack to the worker's log, its day log, and ends the worker,
// which the Engine runs again (#4695).

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/plan"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	plan.RoundWatchdog = func(state, fleet string, limit time.Duration) func(string) func() {
		return worker.Rounds(state, fleet, limit, os.Stderr) //nolint:forbidigo // cli.errors.3: a hung round's stacks, written as it ends, to the stream WatchLog takes into the worker's day log
	}
}
