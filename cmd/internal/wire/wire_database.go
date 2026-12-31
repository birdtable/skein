package wire

// skein-database, as a person's engine stop ends it, each stop recorded, and
// as doctor reads it: whether one holds its lock, and what it says of itself.

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireDatabase() {
	stop, err := edges.WrapDatabaseStop(func(ctx context.Context, state string) (int, error) {
		return databaseclient.Stop(ctx, state, proc.StopDatabase)
	}, recorder, databaseStopLink())
	if err != nil {
		panic(err)
	}
	cmd.Database = cmd.DatabaseProgram{
		Held: databaseclient.Held,
		Stop: stop,
		Health: func(ctx context.Context, state string) (spec.DatabaseHealth, error) {
			p := databaseclient.At(state)
			defer p.Close() // a connection left open keeps it from its rest
			return p.Health(ctx)
		},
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
