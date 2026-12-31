package wire

// skein-database, as a person's engine stop ends it, each stop recorded, and
// as doctor reads it: whether one holds its lock, and what it says of itself.
// A start of another release's Engine has it step the databases first.

import (
	"context"
	"path/filepath"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireDatabase() {
	stop, err := edges.WrapDatabaseStop(func(ctx context.Context, state string) (int, error) {
		return databaseclient.Stop(ctx, state, proc.StopDatabase)
	}, recorder, databaseStopLink())
	if err != nil {
		panic(err)
	}
	step, err := edges.WrapDatabaseStep(func(ctx context.Context, state, program string, databases []string) ([]spec.BrokenDatabase, error) {
		return databaseclient.Starter{
			State: state,
			Start: func() (spec.EngineStarted, error) { return proc.StartDatabase(program, panicLog(state), nil) },
			End:   proc.EndDatabase,
		}.Step(ctx, databases, proc.StopDatabase)
	}, recorder, databaseStepLink())
	if err != nil {
		panic(err)
	}
	cmd.Database = cmd.DatabaseProgram{
		OnDisk: databaseclient.OnDisk,
		Step:   step,
		Held:   databaseclient.Held,
		Stop:   stop,
		Health: func(ctx context.Context, state string) (spec.DatabaseHealth, error) {
			p := databaseclient.At(state)
			defer p.Close() // a connection left open keeps it from its rest
			return p.Health(ctx)
		},
	}
}

// panicLog is the file skein-database's own output goes to under state.
func panicLog(state string) string {
	return filepath.Join(state, names.Engine, spec.DatabasePanicFile)
}

// databaseStepLink is the databases' step's row: skein-database started,
// asked over its socket to open each one, and ended.
func databaseStepLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/database-step",
		Direction: localExec,
		Protocol:  "process: skein-database started, asked on its socket to open each database on disk, and ended",
		R9:        "closed for the command: a step not made starts no Engine, names the database, and exits failed",
	}
}

// databaseStopLink is skein-database's stop's row: the process its lock names
// ended by a person's skein engine stop.
func databaseStopLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/database",
		Direction: localExec,
		Protocol:  "process: the skein-database its lock names, asked to end by a signal and killed where it does not in time",
		R9:        "closed for the command: a stop that fails says skein-database still runs, and exits failed",
	}
}
