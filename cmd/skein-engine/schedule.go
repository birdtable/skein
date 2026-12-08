package main

import (
	"errors"
	"time"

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
		c, err := machine.ReadConfig(path)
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

// doorBounds is [engine]'s door_limit and door_every as the machine file
// under d says them now, the defaults without a file or with one that does
// not read, which the Engine's other reads of it say.
func doorBounds(d paths.Dirs) (limit, every time.Duration) {
	var e machine.Engine
	if path, err := machine.ConfigPath(d); err == nil {
		if c, err := machine.ReadConfig(path); err == nil {
			e = c.Engine
		}
	}
	return e.Door()
}
