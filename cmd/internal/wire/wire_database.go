package wire

// skein-database, as a person's engine stop or restart ends it, each stop
// recorded, and as doctor reads it: whether one holds its lock, and what it says of itself.
// A start of another release's Engine has it step the databases first, and a
// stop on the way back to an older release sets them back. A person's data,
// backup, export and restore ask it, and start it where none runs, and doctor
// reads the last backups and the sizes from it.

import (
	"context"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/folder"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireDatabase() {
	stop, err := edges.WrapDatabaseStop(func(ctx context.Context, state string) (int, error) {
		return databaseclient.Stop(ctx, state, proc.StopDatabase)
	}, recorder, databaseStopLink())
	if err != nil {
		panic(err)
	}
	step, err := edges.WrapDatabaseStep(func(ctx context.Context, state, program string, databases []string, back string) ([]spec.BrokenDatabase, error) {
		return databaseclient.Starter{
			State: state,
			Start: func() (spec.EngineStarted, error) {
				return proc.StartDatabase(program, panicLog(state), databaseArgs())
			},
			End: proc.EndDatabase,
		}.Step(ctx, databases, back, proc.StopDatabase)
	}, recorder, databaseStepLink())
	if err != nil {
		panic(err)
	}
	start, err := edges.WrapDatabaseStart(func(ctx context.Context, state, program string) error {
		p, err := databaseclient.Starter{
			State: state,
			Start: func() (spec.EngineStarted, error) {
				return proc.StartDatabase(program, panicLog(state), databaseArgs())
			},
			End: proc.EndDatabase,
		}.Up(ctx)
		if err != nil {
			return err
		}
		p.Close()
		return nil
	}, recorder, databaseStartLink())
	if err != nil {
		panic(err)
	}
	cmd.Database = cmd.DatabaseProgram{
		Start:  start,
		OnDisk: folder.Databases,
		Step:   step,
		Held:   databaseclient.Held,
		Stop:   stop,
		Health: func(ctx context.Context, state string) (spec.DatabaseHealth, error) {
			p := databaseclient.At(state)
			defer p.Close() // a connection left open keeps it from its rest
			return p.Health(ctx)
		},
	}
	wireDatabases()
}

// wireDatabases has a person's data, backup, export and restore, and doctor,
// ask skein-database for the databases.
func wireDatabases() {
	cmd.EngineBackups = func(state string) spec.EngineBackups {
		return linked(edges.WrapEngineBackups(databaseclient.Databases{Dirs: paths.Dirs{State: state}}, recorder, databaseSocketLink()))
	}
	cmd.EngineRestores = func(state string) spec.EngineRestores {
		return linked(edges.WrapEngineRestores(databaseclient.Databases{Dirs: paths.Dirs{State: state}}, recorder, databaseSocketLink()))
	}
	cmd.EngineExports = func(state string) spec.EngineExports {
		return linked(edges.WrapEngineExports(databaseclient.Databases{Dirs: paths.Dirs{State: state}}, recorder, databaseSocketLink()))
	}
	cmd.RestoreLedger = func(state string) spec.EngineLedger {
		return linked(edges.WrapEngineLedger(databaseclient.Databases{Dirs: paths.Dirs{State: state}}, recorder, databaseSocketLink()))
	}
	cmd.EngineSizes = func(state string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
		r := linked(edges.WrapDatabaseSizeReader(databaseclient.Databases{Dirs: paths.Dirs{State: state}}, recorder, databaseSocketLink()))
		return func(ctx context.Context, since time.Time) ([]spec.DatabaseSize, error) {
			return r.DatabaseSizes(ctx, event.LocalMachine(), since)
		}
	}
}

// panicLog is the file skein-database's own output goes to under state.
func panicLog(state string) string {
	return filepath.Join(state, names.Engine, spec.DatabasePanicFile)
}

// databaseSocketLink is skein-database's socket's row, as a person's data,
// backup, export and restore ask it, and doctor.
func databaseSocketLink() edges.Link {
	return edges.Link{
		Adapter:   "databaseclient",
		Direction: "out, local socket",
		Protocol:  "HTTP over skein-database's Unix socket in skein's state folder",
		R9:        "closed for the command: a program that does not answer is said, nothing is written, and doctor's line is unread",
	}
}

// databaseStartLink is skein-database's start's row, by a person's command
// that finds none running.
func databaseStartLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/database-start",
		Direction: localExec,
		Protocol:  "process: skein-database started, and asked on its socket until it answers",
		R9:        "closed for the command: a program that does not start is said, and nothing is read or written",
	}
}

// databaseArgs is what the machine file says skein-database is started with:
// the defaults without a file, or with one that does not read, which the
// commands' own reads of it say.
func databaseArgs() []string {
	var c roster.Machine
	if d, err := readDirs(); err == nil {
		if path, err := d.MachineFile(); err == nil {
			if read, err := rostertree.ReadMachine(path); err == nil {
				c = read
			}
		}
	}
	return engine.DatabaseArgs(c)
}

// databaseStepLink is the databases' step's row: skein-database started,
// asked over its socket to open each one, or to set it back, and ended.
func databaseStepLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/database-step",
		Direction: localExec,
		Protocol:  "process: skein-database started, asked on its socket to open each database on disk or to set it back to an older release's layout, and ended",
		R9:        "closed for the command: a step not made starts no Engine, names the database, and exits failed; one not set back is named, and exits failed",
	}
}

// databaseStopLink is skein-database's stop's row: the process its lock names
// ended by a person's skein engine stop or restart.
func databaseStopLink() edges.Link {
	return edges.Link{
		Adapter:   "proc/database",
		Direction: localExec,
		Protocol:  "process: the skein-database its lock names, asked to end by a signal and killed where it does not in time",
		R9:        "closed for the command: a stop that fails says skein-database still runs, and exits failed",
	}
}
