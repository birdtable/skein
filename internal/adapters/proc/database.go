package proc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/appdirs"
	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// StartDatabase starts program, skein-database's, with args, detached: in a
// session of its own, out of every Windows job and, under systemd, the unit
// its starter sits in, with its output added to log. It is given none of its starter's environment but
// what names its account's folders, and the system's ordinary priority where
// its starter runs lower, so it gets the processor before builds and tests.
// Its own lock keeps it to one per user.
func StartDatabase(program, log string, args []string) (spec.EngineStarted, error) {
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return spec.EngineStarted{}, fmt.Errorf("skein-database's log folder: %w", err)
	}
	said := saidOf(log, spec.DatabaseLogFile, spec.DatabaseProgram)
	out, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // its own log in skein's state folder
	if err != nil {
		return spec.EngineStarted{}, fmt.Errorf("skein-database's log: %w", err)
	}
	defer out.Close() //nolint:errcheck // the program holds its own copy
	tree, err := startLeavingUnit(startRaised, databaseDetached(program, args, out), out)
	if errors.Is(err, gp.ErrNoBreakaway) {
		return spec.EngineStarted{}, fmt.Errorf(NoWayOut+", and skein-database could end with it (%w)", err)
	}
	if err != nil {
		return spec.EngineStarted{}, err
	}
	if tree.Leader == nil {
		return spec.EngineStarted{}, fmt.Errorf("%s was not started", program)
	}
	s := started(tree)
	s.Said = said
	return s, nil
}

func databaseDetached(program string, args []string, out *os.File) gp.Detached {
	return gp.Detached{
		Path: program, Args: args, Output: out,
		Env:       append(gp.Bare(appdirs.Vars()...), spec.DatabaseDayLogEnv+"=1"),
		Breakaway: true, AllowBreakaway: true, LeaveUnit: true, Priority: gp.PriorityReset,
	}
}

// startLeavingUnit starts d, and where it cannot leave its starter's systemd
// unit (no systemd-run, no manager that answers) starts it inside it, saying
// why in log: it then ends when the unit does.
func startLeavingUnit(start func(gp.Detached) (gp.Tree, error), d gp.Detached, log io.Writer) (gp.Tree, error) {
	tree, err := start(d)
	if !errors.Is(err, gp.ErrNoLeaveUnit) {
		return tree, err
	}
	fmt.Fprintf(log, "skein-database stays in its starter's systemd unit, and ends with it: %v\n", err) //nolint:errcheck // a log that takes no line stops no start
	d.LeaveUnit = false
	return start(d)
}

// databaseGrace is how long a skein-database that hangs, and is ended for it,
// gets to close its databases.
const databaseGrace = 5 * time.Second

// ErrNotThatProcess is an end refused because the pid is not, or can't be
// shown to be, the process the lock's note names.
var ErrNotThatProcess = errors.New("it was not ended")

// EndDatabase ends the skein-database whose lock's note names pid and start,
// where pid is still the process that started then. One that is gone is no
// error; a start that is not known, or another's, is ErrNotThatProcess.
func EndDatabase(pid int, start string) error { return endDatabase(pid, start, databaseGrace) }

// StopDatabase is EndDatabase for one that serves, which a person's command
// stops: it gets spec.DatabaseStopWait to answer what it was asked and close
// its databases.
func StopDatabase(pid int, start string) error {
	return endDatabase(pid, start, spec.DatabaseStopWait)
}

func endDatabase(pid int, start string, grace time.Duration) error {
	born, err := gp.StartOf(pid)
	switch {
	case errors.Is(err, gp.ErrNoProcess):
		return nil
	case err != nil:
		return fmt.Errorf("%w: when process %d started can't be read: %w", ErrNotThatProcess, pid, err)
	case !StartMatches(start, born):
		return fmt.Errorf("%w: process %d is not the one the lock names", ErrNotThatProcess, pid)
	}
	end, err := gp.EndTree(pid, grace)
	if errors.Is(err, gp.ErrStale) {
		return nil
	}
	if err == nil && len(end.Alive) > 0 {
		err = errors.New("it still runs")
	}
	if err != nil {
		return fmt.Errorf("process %d could not be ended: %w", pid, err)
	}
	return nil
}
