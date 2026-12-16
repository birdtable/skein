package cmd

import (
	"context"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineTellMemory tells the Engine's socket in a state folder a worker's Go
// memory; nil tells none, as in a test that sets none.
var EngineTellMemory func(state string) func(context.Context, spec.EngineWorkerMemory) error //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// OwnCPU reads this process's own CPU time, user and system; nil, as in a
// build that wires none, leaves a round's CPU unread.
var OwnCPU func() (time.Duration, error) //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// workerRounds is what measures the cost of fl's worker's rounds.
func workerRounds(fl *crew) *engine.Rounds {
	return &engine.Rounds{CPU: OwnCPU, Now: fl.Now, Asked: func() engine.Asked {
		asks, lines := ledger.Asked()
		return engine.Asked{Asks: asks, Lines: lines}
	}}
}

// rowsAndMemory is the sender of fl's rows, with the worker's Go memory and
// the last rounds cost keeps told beside them. The worker's Go memory is
// held to what machine.toml's [engine] says as it starts.
func rowsAndMemory(ctx context.Context, fl *crew, cost *engine.Rounds) loop.RowSender {
	if EngineTellMemory != nil {
		engine.TellMemory(ctx, EngineTellMemory(fl.Dirs.State), fl.Roster.Project, cost)
		engine.FollowWorkerMemory(ctx, workerMemory(fl))
	}
	return agentrows.New(EngineRows(fl.Dirs.State), fl.Roster.Project)
}

// workerMemory is what fl's worker holds its Go memory to: [engine]
// worker_memory and worker_gc, and whether its environment set GOMEMLIMIT
// or GOGC, which it keeps.
func workerMemory(fl *crew) engine.MemoryHold {
	e := machineOf(fl.Tree.Machine).Engine
	limit, off := e.WorkerMemoryLimit()
	_, limitSet := os.LookupEnv("GOMEMLIMIT") //nolint:forbidigo // the Go runtime's own setting, which a person's GOMEMLIMIT keeps
	_, gcSet := os.LookupEnv("GOGC")          //nolint:forbidigo // the Go runtime's own setting, which a person's GOGC keeps
	return engine.MemoryHold{Limit: limit, Off: off, GCPercent: e.WorkerGCPercent(), LimitSet: limitSet, GCSet: gcSet}
}
