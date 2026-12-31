package upkeep

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A backup copies each held database in its program's order, and one that
// fails stops none of the others.
//
// What it costs when this fails: one full disk or broken database, and the
// fleets after it have no backup with nothing saying so.
func TestABackupCopiesEveryDatabaseAndSaysWhichFailed(t *testing.T) {
	t.Parallel()
	k := &Keeper{Disk: disk{bad: "fleet-acme"}}
	got := k.Backup(t.Context(), named("machine", "fleet-acme", "fleet-tidy"), "/b", 2)
	want := []spec.DatabaseBackup{{Database: "machine", Path: "/b/machine"}, {Database: "fleet-acme", Error: "no room"}, {Database: "fleet-tidy", Path: "/b/fleet-tidy"}}
	if !slices.Equal(got, want) {
		t.Errorf("Backup: %+v, want %+v", got, want)
	}
}

// A Keeper with no Disk says for each database that it makes no backup, and
// refuses a restore and an export.
//
// What it costs when this fails: a build with no database answers a backup
// that was never made, or falls over the ask.
func TestAKeeperWithNoDiskCopiesNothing(t *testing.T) {
	t.Parallel()
	k, h := &Keeper{}, named("machine", "fleet-acme")
	for _, got := range [][]spec.DatabaseBackup{k.Backup(t.Context(), h, "/b", 1), k.Last(h, "/b")} {
		if len(got) != 2 || !strings.Contains(got[0].Error, "makes no backup") || !strings.Contains(got[1].Error, "makes no backup") {
			t.Errorf("answered %+v, want each database refused", got)
		}
	}
	if _, err := k.Restore(t.Context(), "acme", "/b/fleet-acme"); err == nil {
		t.Error("it answered a restore")
	}
	if _, err := k.Export(t.Context(), nil, "first"); err == nil {
		t.Error("it answered an export")
	}
}
