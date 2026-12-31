package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// databaseDown is skein-database not running until a command starts it, and
// how often one did.
func databaseDown(t *testing.T) *int {
	t.Helper()
	starts := new(int)
	swap(t, &Database, DatabaseProgram{
		Health: func(context.Context, string) (spec.DatabaseHealth, error) {
			if *starts == 0 {
				return spec.DatabaseHealth{}, spec.ErrDatabaseDown
			}
			return spec.DatabaseHealth{}, nil
		},
		Start: func(context.Context, string, string) error { *starts++; return nil },
	})
	swap(t, &Runnable, func(string) bool { return true })
	return starts
}

// backup and export, run by a person while neither program runs, start
// skein-database and never the Engine, and say so. A dry run plans from what
// is on disk and starts nothing, and an agent's is refused.
//
// What it costs when this fails: a backup waits on an Engine that can't
// start, which is when a person wants one most.
func TestAPersonsBackupAndExportStartTheDatabaseAlone(t *testing.T) {
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	for _, c := range []struct {
		name, reads string
		run         func(asked *int) int
	}{
		{"backup", "skein-database started to back the databases up (", func(asked *int) int {
			databases := &fakeBackups{}
			defer func() { *asked = len(databases.asked) }()
			swap(t, &EngineBackups, func(string) spec.EngineBackups { return databases })
			return Backup(t.Context(), d, BackupOptions{To: filepath.Join(root, "backups"), Keep: 1})
		}},
		{"export", "skein-database started to read the records (", func(asked *int) int {
			database := &fakeExports{}
			defer func() { *asked = len(database.asked) }()
			swap(t, &EngineExports, func(string) spec.EngineExports { return database })
			return Export(t.Context(), d, ExportOptions{Fleet: "acme"})
		}},
	} {
		for _, who := range []struct {
			name, agent         string
			code, starts, asked int
		}{{"person", "", 0, 1, 1}, {"dry run", "", 0, 0, 0}, {"agent", "hub", ending.Code(ending.Refused), 0, 0}} {
			t.Run(c.name+" by "+who.name, func(t *testing.T) {
				unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
				engineHere(t, &fakeDoor{}, unit)
				starts, asked := databaseDown(t), 0
				dryRun(t, who.name == "dry run")
				t.Setenv("SKEIN_AGENT", who.agent)
				out, code := capture(t, func() int { return c.run(&asked) })
				if code != who.code || *starts != who.starts || asked != who.asked || unit.starts != 0 || strings.Contains(out, c.reads) != (who.starts > 0) {
					t.Errorf("exit %d, %d starts, %d asks and %d starts of the Engine, want %d, %d, %d and 0:\n%s", code, *starts, asked, unit.starts, who.code, who.starts, who.asked, out)
				}
			})
		}
	}
}

// A skein-database that is missing, or that does not start, ends the command
// not ready with why, and nothing is asked of it.
//
// What it costs when this fails: a person is told that a program does not
// answer, and never that it is not installed.
func TestADatabaseThatCannotStartIsSaid(t *testing.T) { //nolint:paralleltest // serial: it swaps Database
	d := paths.Dirs{State: isolate.TempDir(t)}
	databaseDown(t)
	wake := func(want string) {
		t.Helper()
		cause, code, out := causeOf(t, func() int { return wakeDatabase(t.Context(), d, "to read the data", false) })
		if code != ending.Code(ending.NotReady) || !strings.Contains(out, want) || cause != reasons.CauseDatabaseDown {
			t.Errorf("exit %d for %q, want not ready, %q and its cause:\n%s", code, cause, want, out)
		}
	}
	Runnable = func(string) bool { return false }
	wake("skein-database is missing")
	Runnable = func(string) bool { return true }
	Database.Start = func(context.Context, string, string) error { return errors.New("its log can't be written") }
	wake("skein-database could not be started: its log can't be written")
}
