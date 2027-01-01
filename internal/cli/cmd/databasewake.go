package cmd

// A person's command that reads or orders skein-database (data, backup,
// export, restore) starts it as one step where none runs, and says so in one
// line on stderr, before the answer. An agent's and a dry run start nothing
// and say what is unread. None of them needs the Engine.

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// databaseDry is what a --dry-run that needs skein-database says with none running.
const databaseDry = "unread: " + spec.DatabaseTitle + " isn't running, and --dry-run starts nothing"

// databaseUnread is what an agent's read says with none running.
const databaseUnread = "unread: " + spec.DatabaseTitle + " isn't running; a person's command starts it"

// errNoDatabaseHere is a read with no skein-database wired or no state folder.
var errNoDatabaseHere = errors.New("no " + spec.DatabaseTitle + " is reached from here")

// wakeDatabase finds skein-database up, or starts it for a person's command,
// saying why in reads ("to read the data"), which quiet leaves out, as --json
// does. 0 where the command goes on: a program that answers, or whose answer
// is unread, which the command's own request then says.
func wakeDatabase(ctx context.Context, d paths.Dirs, reads string, quiet bool) int {
	if Database.Health == nil || Database.Start == nil || d.State == "" {
		return 0
	}
	if _, err := Database.Health(ctx, d.State); !errors.Is(err, spec.ErrDatabaseDown) {
		return 0
	}
	if agentEnv() != "" || ui.Run.DryRun {
		why := databaseUnread
		if ui.Run.DryRun {
			why = databaseDry
		}
		ui.Aside(why)
		return because(reasons.CauseDatabaseDown, ending.Code(ending.NotReady))
	}
	program := engine.DatabaseBeside(EngineBeside(skeinPath()))
	if Runnable != nil && !Runnable(program) {
		return because(reasons.CauseDatabaseDown, ending.As(ending.NotReady, ui.Die(programMissing, program)))
	}
	began := time.Now()
	if err := Database.Start(ctx, d.State, program); err != nil {
		return because(reasons.CauseDatabaseDown, ending.As(ending.NotReady, ui.Die("%s could not be started: %v", spec.DatabaseTitle, err)))
	}
	if !quiet && !ui.Run.Quiet {
		ui.Aside(spec.DatabaseTitle + " started " + reads + " (" + seconds(time.Since(began)) + ")")
	}
	return 0
}
