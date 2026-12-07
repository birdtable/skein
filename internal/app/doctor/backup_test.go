package doctor_test

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a database with no backup, or an old one,
// reads as backed up.
func TestDoctorSaysEachDatabasesBackup(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	got := doctor.BackupLines("/b", []spec.DatabaseBackup{
		{Database: "machine", Path: "/b/m", Taken: now.Add(-3 * time.Hour)},
		{Database: "fleet-acme", Path: "/b/a", Taken: now.Add(-72 * time.Hour)},
		{Database: "fleet-new"},
		{Database: "fleet-shut", Error: "permission denied"},
	}, now)
	want := []string{
		"backup of machine: 3 hours old, /b/m",
		"backup of fleet-acme: 3 days old, /b/a",
		"backup of fleet-new: none yet in /b",
		"backup of fleet-shut: not read: permission denied",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
