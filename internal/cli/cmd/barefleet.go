package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/bareclone"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// roundRepairs is the round's first step: a fleet clone a repo's own hook
// wrote core.bare=true into is set back, each repair told, since its phase
// read blocks every lane's push; then the roster clone is brought current
// (rosterCurrent), whose three lines it returns.
func roundRepairs(ctx context.Context, fl *crew) (applied, line, unread string) {
	repaired, left := bareclone.Repair(ctx, GitWrite, fl.Dirs, fl.Roster.Project, fl.By, cloneDirs(fl.Dirs, fl.Roster))
	for _, r := range repaired {
		con.Change("%s", r)
	}
	for _, l := range left {
		ui.Warn("%s", l)
	}
	return rosterCurrent(ctx, fl.Dirs, fl.Roster, fl.By)
}

// bareNotes are the repairs the next round will make, shown by the plan
// before it makes them (R1).
func (fl *crew) bareNotes(ctx context.Context) []string {
	return bareclone.Planned(ctx, GitWrite, cloneDirs(fl.Dirs, fl.Roster))
}

// bareWarnings are the clones of the roster at file that have a work tree
// and core.bare=true, each as the line that names it and its repair. A round
// repairs one itself under --apply; doctor changes none (R1).
func bareWarnings(ctx context.Context, folders paths.Dirs, file string) []string {
	f := rosterAt(folders, file)
	if f == nil {
		return nil
	}
	return bareclone.Lines(ctx, GitWrite, cloneDirs(folders, f))
}
