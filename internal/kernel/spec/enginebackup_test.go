package spec

import (
	"testing"
	"time"
)

// A backup's file name says whose it is and when it was taken; another
// database's, whose name begins the same, and a file named any other way are
// no backup of it.
//
// What it costs when this fails: a fleet is restored from another fleet's
// record, or a backup's age is made up.
func TestABackupsNameSaysWhoseAndWhen(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	if got, ours := BackupTaken("fleet-acme", "fleet-acme-"+at.Format(BackupStamp)); !ours || !got.Equal(at) {
		t.Errorf("its own: %v, %v", got, ours)
	}
	for _, file := range []string{"fleet-acme-2-" + at.Format(BackupStamp), "machine-" + at.Format(BackupStamp), "fleet-acme.duckdb", at.Format(BackupStamp), ""} {
		if _, ours := BackupTaken("fleet-acme", file); ours {
			t.Errorf("%q is taken as fleet-acme's backup", file)
		}
	}
}
