package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// databasePID is the process the tests' skein-database runs as.
const databasePID = 4242

// databaseHere wires a skein-database that runs, answers build as its own and
// ends on a stop, or fails one with fails. ended is what each stop found of
// door's Engine: whether it had ended.
func databaseHere(t *testing.T, door *fakeDoor, build string, fails error) (ended *[]bool) {
	t.Helper()
	ended = new([]bool)
	swap(t, &Database, DatabaseProgram{
		Held: func(string) (int, bool, error) { return databasePID, true, nil },
		Stop: func(context.Context, string) (int, error) {
			*ended = append(*ended, door.upAt == 0)
			return databasePID, fails
		},
		Health: func(context.Context, string) (spec.DatabaseHealth, error) {
			return spec.DatabaseHealth{PID: databasePID, Build: build}, nil
		},
	})
	return ended
}

// A person's stop and restart end skein-database once the Engine has ended,
// and with no Engine running too, and their plan says so; a dry run and an
// agent's stop leave it.
//
// What it costs when this fails: a stopped skein leaves a process that holds
// the databases, the Engine's last writes find them gone, or a restart leaves
// a write that hangs and the [store] values before.
func TestAStopEndsTheDatabaseAfterTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	d := envDirs(t)
	for _, c := range []struct {
		what         string
		who          string
		down         bool // no Engine runs
		again, dry   bool
		stops, plans int
	}{
		{what: "a stop", stops: 1, plans: 1},
		{what: "a stop with no Engine", down: true, stops: 1, plans: 1},
		{what: "a dry stop", dry: true, plans: 1},
		{what: "a dry stop with no Engine", down: true, dry: true, plans: 1},
		{what: "a restart", again: true, stops: 1, plans: 1},
		{what: "a restart with no Engine", again: true, down: true, stops: 1, plans: 1},
		{what: "a dry restart", again: true, dry: true, plans: 1},
		{what: "a dry restart with no Engine", again: true, down: true, dry: true, plans: 1},
		{what: "an agent's stop", who: "hub"},
	} {
		door := stopDoor()
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseRunning}}
		if c.down {
			door.upAt = 0
		}
		if c.again {
			unit.job.Phase = spec.PhaseStopped // as the service reads it after the stop
		}
		engineHere(t, door, unit)
		dryRun(t, c.dry)
		ended := databaseHere(t, door, "", nil)
		out, _ := capture(t, func() int { return engineStop(t.Context(), d, c.who, c.again, EngineStopOptions{}) })
		if len(*ended) != c.stops || slices.Contains(*ended, false) {
			t.Errorf("%s: stops of the database, each by whether the Engine had ended: %v, want %d:\n%s", c.what, *ended, c.stops, out)
		}
		if n := strings.Count(out, " skein-database, process 4242"); n != c.plans {
			t.Errorf("%s: its plan names the database %d times, want %d:\n%s", c.what, n, c.plans, out)
		}
		if says := strings.Contains(out, "skein-database is stopped too"); says != (c.stops > 0 && !c.again) {
			t.Errorf("%s: it says the database is stopped: %t:\n%s", c.what, says, out)
		}
	}
}

// A stop that ended the Engine and not skein-database says which still runs,
// and fails.
//
// What it costs when this fails: a script removes skein's files under a
// process that still writes.
func TestAStopThatLeavesTheDatabaseFails(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	d := envDirs(t)
	door := stopDoor()
	engineHere(t, door, &fakeEngineUnit{})
	dryRun(t, false)
	databaseHere(t, door, "", errors.New("process 4242 still runs"))
	out, code := capture(t, func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{}) })
	if code != ending.Code(ending.Failed) {
		t.Errorf("exit %d, want failed:\n%s", code, out)
	}
	says(t, "the stop", out, "the Engine is stopped", "skein-database was not stopped", "process 4242 still runs")
}

// A restart that can't end skein-database, with an Engine before it or none,
// names the process, starts no Engine beside it and fails.
//
// What it costs when this fails: a restart says the Engine is up while the
// write that hangs, which it was typed to end, still holds the databases.
func TestARestartThatLeavesTheDatabaseStartsNoEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	d := envDirs(t)
	for _, down := range []bool{false, true} {
		door := stopDoor()
		if down {
			door.upAt = 0
		}
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		engineHere(t, door, unit)
		dryRun(t, false)
		databaseHere(t, door, "", errors.New("process 4242 still runs"))
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) })
		if code != ending.Code(ending.Failed) || unit.starts != 0 {
			t.Errorf("no Engine before it %t: exit %d and %d starts, want failed and none:\n%s", down, code, unit.starts, out)
		}
		says(t, "the restart", out, "was not started again", "skein-database was not stopped", "process 4242 still runs", "engine restart tries again")
	}
}

// Doctor names each of the two programs that is not beside this skein.
//
// What it costs when this fails: an install with half its programs reads as
// whole until a command fails.
func TestDoctorNamesTheProgramThatIsMissing(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineBeside and Runnable
	bin := isolate.TempDir(t)
	swap(t, &EngineBeside, func(string) string { return filepath.Join(bin, "skein-engine") })
	for _, missing := range []string{"", "skein-engine", "skein-database"} {
		swap(t, &Runnable, func(p string) bool {
			return missing == "" || !strings.HasPrefix(filepath.Base(p), missing)
		})
		got := missingPrograms()
		if missing == "" && len(got) != 0 {
			t.Errorf("with both there: %q", got)
		}
		if missing != "" && (len(got) != 1 || !strings.HasPrefix(got[0], filepath.Join(bin, missing))) {
			t.Errorf("without %s: %q", missing, got)
		}
	}
	swap(t, &Runnable, nil)
	if got := missingPrograms(); len(got) != 0 {
		t.Errorf("with no way to tell: %q", got)
	}
}

// Doctor says a skein-database that runs is of another build than this skein,
// with both builds and what ends it, and that one's build can't be read.
//
// What it costs when this fails: after an upgrade the old program keeps the
// databases, and nothing says so.
func TestDoctorNamesADatabaseOfAnotherBuild(t *testing.T) { //nolint:paralleltest // serial: it swaps Database, EngineDoor and thisBuild
	state := isolate.TempDir(t)
	swap(t, &EngineDoor, nil)
	swap(t, &thisBuild, Build("v0.9.0", "abc1234"))
	mine := spec.DatabaseProgram + " " + thisBuild.String()
	old := spec.DatabaseProgram + " " + Build("v0.8.0", "def5678").String()
	door := &fakeDoor{}

	databaseHere(t, door, mine, nil)
	if got := oldPrograms(t.Context(), state); len(got) != 0 {
		t.Errorf("one of this build: %q", got)
	}
	databaseHere(t, door, old, nil)
	got := oldPrograms(t.Context(), state)
	if len(got) != 1 {
		t.Fatalf("one of another build: %q", got)
	}
	says(t, "doctor", got[0], "Skein Database v0.8.0 (def5678) runs", thisBuild.String(), "skein engine stop")

	Database.Health = func(context.Context, string) (spec.DatabaseHealth, error) {
		return spec.DatabaseHealth{}, errors.New("no answer")
	}
	if got := oldPrograms(t.Context(), state); len(got) != 1 || !strings.Contains(got[0], "not read") {
		t.Errorf("one that does not answer: %q", got)
	}
	Database.Held = func(string) (int, bool, error) { return 0, false, nil }
	if got := oldPrograms(t.Context(), state); len(got) != 0 {
		t.Errorf("none running: %q", got)
	}
	swap(t, &thisBuild, buildname.Build{})
	if got := oldPrograms(t.Context(), state); len(got) != 0 {
		t.Errorf("a skein that knows no build of its own: %q", got)
	}
}

// Doctor names each database that skein-database can't open, with why, and a
// skein that knows no build of its own says it too.
//
// What it costs when this fails: a fleet whose database answers nothing looks
// well, and a person looks for the fault elsewhere.
func TestDoctorNamesADatabaseThatIsNotOpen(t *testing.T) { //nolint:paralleltest // serial: it swaps Database, EngineDoor and thisBuild
	state := isolate.TempDir(t)
	swap(t, &EngineDoor, nil)
	swap(t, &thisBuild, buildname.Build{})
	databaseHere(t, &fakeDoor{}, "", nil)
	if got := brokenDatabases(t.Context(), state); len(got) != 0 {
		t.Errorf("with each one open: %q", got)
	}
	Database.Health = func(context.Context, string) (spec.DatabaseHealth, error) {
		return spec.DatabaseHealth{Broken: []spec.BrokenDatabase{{Name: "fleet-acme", Reason: "the disk does not answer"}}}, nil
	}
	got := brokenDatabases(t.Context(), state)
	if len(got) != 1 {
		t.Fatalf("with one not open: %q", got)
	}
	says(t, "doctor", got[0], "fleet-acme", "the disk does not answer", "tries again", "skein data restore")
	Database.Held = func(string) (int, bool, error) { return 0, false, nil }
	if got := brokenDatabases(t.Context(), state); len(got) != 0 {
		t.Errorf("none running: %q", got)
	}
}
