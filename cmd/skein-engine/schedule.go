package main

import (
	"errors"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// backupSchedule is the standing backup as the machine file under d says it
// now: none without a file or an every.
func backupSchedule(d paths.Dirs) func() (spec.BackupSchedule, error) {
	return func() (spec.BackupSchedule, error) {
		path, err := machine.ConfigPath(d)
		if err != nil {
			return spec.BackupSchedule{}, err
		}
		c, err := rostertree.ReadMachine(path)
		if errors.Is(err, machine.ErrNoConfig) {
			return spec.BackupSchedule{}, nil
		}
		if err != nil {
			return spec.BackupSchedule{}, err
		}
		to, err := d.Expand(c.Backup.To)
		if err != nil {
			return spec.BackupSchedule{}, err
		}
		return spec.BackupSchedule{To: to, Every: c.Backup.Interval(), Keep: c.BackupKeep()}, nil
	}
}

// jobHistoryKeep is how long skein job's runs are kept, as the machine file
// under d says it now: [engine] job_history_days, its default without a file
// or where the file can't be read, since a run is never kept for good.
func jobHistoryKeep(d paths.Dirs) func() time.Duration {
	return engineTime(d, roster.Engine.JobHistoryKeep)
}

// engineTime is one time of [engine], which of says, as the machine file
// under d says it at each call: its default without a file or where the file
// can't be read.
func engineTime(d paths.Dirs, of func(roster.Engine) time.Duration) func() time.Duration {
	return func() time.Duration {
		var e roster.Engine
		if path, err := machine.ConfigPath(d); err == nil {
			if c, err := rostertree.ReadMachine(path); err == nil {
				e = c.Engine
			}
		}
		return of(e)
	}
}

// doorBounds is [engine]'s door_limit and door_every as the machine file
// under d says them now, the defaults without a file or with one that does
// not read, which the Engine's other reads of it say.
func doorBounds(d paths.Dirs) (limit, every time.Duration) {
	var e roster.Engine
	if path, err := machine.ConfigPath(d); err == nil {
		if c, err := rostertree.ReadMachine(path); err == nil {
			e = c.Engine
		}
	}
	return e.Door()
}

// bounded is w with the machine file's worker bound under d: the pause after
// a first end, the window and the most ends in it. A file that can't be
// read keeps the defaults, which the start says.
func bounded(d paths.Dirs, w spec.Workers, say func(string, ...any)) spec.Workers {
	var e roster.Engine
	if path, err := machine.ConfigPath(d); err == nil {
		c, err := rostertree.ReadMachine(path)
		switch {
		case err == nil:
			e = c.Engine
		case !errors.Is(err, machine.ErrNoConfig) && say != nil:
			say("could not read the machine file for the bound on a loop's ends: %v; the defaults hold", err)
		}
	}
	var gap time.Duration
	w.Most, w.Window, gap = e.WorkerBound()
	w.Again = gap
	return w
}
