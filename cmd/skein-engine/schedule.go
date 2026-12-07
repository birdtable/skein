package main

import (
	"errors"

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
