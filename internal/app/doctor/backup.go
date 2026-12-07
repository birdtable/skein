package doctor

import (
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// NoBackup is what doctor says where the machine file names no folder.
const NoBackup = "backup: no backup set ([backup] to in machine.toml)"

// BackupLines says, for each database, how old its newest backup in folder
// is at now and which file it is, or that there is none there.
func BackupLines(folder string, found []spec.DatabaseBackup, now time.Time) []string {
	lines := make([]string, 0, len(found))
	for _, b := range found {
		line := "backup of " + b.Database + ": "
		switch {
		case b.Error != "":
			line += "not read: " + b.Error
		case b.Taken.IsZero():
			line += "none yet in " + folder
		default:
			line += Age(now.Sub(b.Taken)) + " old, " + b.Path
		}
		lines = append(lines, line)
	}
	return lines
}

// Age is d in its largest whole unit: days, hours or minutes.
func Age(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return strconv.Itoa(int(d/(24*time.Hour))) + " days"
	case d >= 2*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " hours"
	}
	return strconv.Itoa(int(max(d, 0)/time.Minute)) + " minutes"
}
