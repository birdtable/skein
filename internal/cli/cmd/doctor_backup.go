package cmd

// What doctor says of the backups: where machine.toml's [backup] to is set,
// skein-engine says each database's newest there; app/doctor words it.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// readBackups is doctor's backup lines under d, and what of them could not
// be read. A machine.toml that does not read is said by doctor already.
func readBackups(ctx context.Context, d paths.Dirs, r *DoctorReport) []string {
	mc, err := thisMachineConfig(d)
	if err != nil {
		return nil
	}
	if mc.Backup.To == "" {
		return []string{doctor.NoBackup}
	}
	folder, err := d.Expand(mc.Backup.To)
	if err != nil {
		r.Unread = append(r.Unread, "the backups: [backup] to: "+err.Error())
		return nil
	}
	if EngineBackups == nil || d.State == "" {
		r.Unread = append(r.Unread, "the backups in "+folder+": no skein-engine is reached from here")
		return nil
	}
	found, err := EngineBackups(d.State).Last(ctx, folder)
	if err != nil {
		r.Unread = append(r.Unread, "the backups in "+folder+": "+err.Error())
		return nil
	}
	return doctor.BackupLines(folder, found, time.Now())
}
