package cmd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeBackups is the Engine's backup as a test sets it, its asks recorded.
type fakeBackups struct {
	asked []string
	held  error
	made  []spec.DatabaseBackup
}

func (f *fakeBackups) Held(context.Context) (spec.EngineFleets, error) {
	return spec.EngineFleets{Contract: spec.DoorVersion, Fleets: []spec.EngineFleet{{Name: "acme"}}}, f.held
}

func (f *fakeBackups) Backup(_ context.Context, folder string, keep int) ([]spec.DatabaseBackup, error) {
	f.asked = append(f.asked, folder+" "+strconv.Itoa(keep))
	return f.made, nil
}

func (f *fakeBackups) Last(_ context.Context, folder string) ([]spec.DatabaseBackup, error) {
	f.asked = append(f.asked, "last "+folder)
	return f.made, f.held
}

// Doctor says no backup is set without asking the Engine; with [backup] to
// it says each database's, and an Engine that does not answer is unread.
//
// What it costs when this fails: a machine with no backup looks like one
// with.
func TestDoctorReadsTheBackups(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineBackups
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	engine := &fakeBackups{made: []spec.DatabaseBackup{{Database: "machine"}}}
	swap(t, &EngineBackups, func(string) spec.EngineBackups { return engine })
	read := func() (r DoctorReport) { r.Disk = readBackups(t.Context(), d, &r); return r }

	if r := read(); !slices.Equal(r.Disk, []string{doctor.NoBackup}) || len(r.Unread) != 0 || len(engine.asked) != 0 {
		t.Fatalf("none set: %+v %v, asked %v", r.Disk, r.Unread, engine.asked)
	}
	if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte("[backup]\nto = \"~/set\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(root, "set")
	if r := read(); !slices.Equal(r.Disk, []string{"backup of machine: none yet in " + to}) || !slices.Equal(engine.asked, []string{"last " + to}) {
		t.Fatalf("[backup] set: %+v, asked %v", r.Disk, engine.asked)
	}
	engine.held = spec.ErrEngineDown
	if r := read(); len(r.Disk) != 0 || len(r.Unread) != 1 {
		t.Fatalf("the Engine down: %+v %v", r.Disk, r.Unread)
	}
}

// backup names each database in a dry run and writes nothing (R1); with
// it asks the Engine once, with --to and
// --keep or else [backup]'s; it fails where no folder is set, the Engine is
// down, or a database was not backed up.
//
// What it costs when this fails: a person believes there is a backup where
// there is none.
func TestBackupPlansThenAsksTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineBackups and con.DryRun()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	engine := &fakeBackups{made: []spec.DatabaseBackup{{Database: "machine", Path: "m"}}}
	swap(t, &EngineBackups, func(string) spec.EngineBackups { return engine })
	run := func(o BackupOptions) (string, int) {
		return capture(t, func() int { return Backup(t.Context(), d, o) })
	}
	to := filepath.Join(root, "backups")

	dryRun(t, true)
	out, code := run(BackupOptions{To: to})
	if _, err := os.Stat(to); code != 0 || len(engine.asked) != 0 || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a dry run: code %d, asked %v, folder %v", code, engine.asked, err)
	}
	says(t, "the plan", out, "would copy", "the machine's database into", "acme's database into", to, "dry run, nothing written")

	dryRun(t, false)
	if out, code = run(BackupOptions{To: to, Keep: 2}); code != 0 || !slices.Equal(engine.asked, []string{to + " 2"}) {
		t.Fatalf("the backup: code %d, asked %v:\n%s", code, engine.asked, out)
	}
	if out, code = run(BackupOptions{}); code == 0 || len(engine.asked) != 1 {
		t.Fatalf("no folder set: code %d, asked %v", code, engine.asked)
	}
	says(t, "no folder", out, "no backup is set")
	if err := os.WriteFile(filepath.Join(root, "machine.toml"), []byte("[backup]\nto = \"~/set\"\nkeep = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code = run(BackupOptions{}); code != 0 || engine.asked[1] != filepath.Join(root, "set")+" 3" {
		t.Fatalf("[backup]: code %d, asked %v:\n%s", code, engine.asked, out)
	}

	engine.made = []spec.DatabaseBackup{{Database: "machine", Path: "m"}, {Database: "fleet-acme", Error: "the disk is full"}}
	out, code = run(BackupOptions{})
	if code == 0 {
		t.Error("a database not backed up ended 0")
	}
	says(t, "a failed database", out, "fleet-acme was not backed up whole: the disk is full")

	engine.held, engine.asked = spec.ErrEngineDown, nil
	if out, code = run(BackupOptions{}); code == 0 || len(engine.asked) != 0 {
		t.Fatalf("the Engine down: code %d, asked %v", code, engine.asked)
	}
	says(t, "the Engine down", out, "skein-engine does not answer", "nothing is backed up")
}
