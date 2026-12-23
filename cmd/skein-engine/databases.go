//go:build cgo

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// hasDatabase is whether this build opens its databases: DuckDB needs cgo.
const hasDatabase = true

// databases opens the engine's databases in skein's state folder: the
// machine's and each fleet's, each through its one writer, on the share
// the machine file says as it opens (shares).
type databases struct{ dirs paths.Dirs }

func (b databases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	_, share := shares(b.dirs, "")
	return store.OpenMachineWriterOn(ctx, b.dirs, share)
}

// Fleet opens name's database through its one writer, which keeps each
// session's start as its agent's binding as it takes the start's event in,
// by the hook's rules and the process table's reading of liveness.
func (b databases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	share, _ := shares(b.dirs, name)
	w, err := store.OpenFleetWriterOn(ctx, b.dirs, name, share)
	if err != nil {
		return nil, err
	}
	w.BindStarts(func(e spec.SpoolEvent, old spec.Binding, err error) (spec.Binding, bool, string) {
		return hooks.BindAtStart(e, old, err, proc.Alive)
	})
	return w, nil
}

// shares is [store]'s threads, memory and machine_memory as the machine
// file under d says them now: the share fleet's database ("" for none) and
// the machine's are opened on, the defaults without a file or with one that
// does not read, which the Engine's other reads of it say. A bound the file
// leaves unset fits the database's file as it is now (spec's Fit), so a
// database opened again, after its idle close, takes a change to the file
// and the size it grew to.
func shares(d paths.Dirs, fleet string) (fl, mach spec.DatabaseShare) {
	var c roster.Machine
	if path, err := machine.ConfigPath(d); err == nil {
		if read, err := rostertree.ReadMachine(path); err == nil {
			c = read
		}
	}
	return c.SizedShares(sizeOf(d.FleetDatabase, fleet), sizeOf(func(string) (string, error) { return d.MachineDatabase() }, "machine"))
}

// sizeOf is the bytes on disk of the database at at(name), 0 for no name,
// a database not made yet, or a size that does not read: Fit's floor.
func sizeOf(at func(string) (string, error), name string) int64 {
	if name == "" {
		return 0
	}
	p, err := at(name)
	if err != nil {
		return 0
	}
	n, err := store.FileSize(p)
	if err != nil {
		return 0
	}
	return n
}

// Has is whether name's database was made.
func (b databases) Has(name string) (bool, error) {
	return store.HasFleet(b.dirs, name)
}

// Size is process.Sizer's: the bytes the database name, "machine" or
// "fleet-<name>", takes on disk.
func (b databases) Size(name string) (int64, error) {
	p, err := b.path(name)
	if err != nil {
		return 0, err
	}
	return store.FileSize(p)
}

// path is where the database named as Size names it sits.
func (b databases) path(name string) (string, error) {
	if fleet, ok := strings.CutPrefix(name, "fleet-"); ok {
		return b.dirs.FleetDatabase(fleet)
	}
	return b.dirs.MachineDatabase()
}

// Files is process.Filer's: the bytes of the database named as Size names
// it, its file and its write-ahead log apart.
func (b databases) Files(name string) (file, wal int64, err error) {
	p, err := b.path(name)
	if err != nil {
		return 0, 0, err
	}
	return store.FileSizes(p)
}

// restoreMachine is Restore of the machine's database.
func (b databases) restoreMachine(ctx context.Context, backup string) (string, error) {
	found, err := store.Backups(filepath.Dir(backup), "machine")
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(found, func(f store.BackupFile) bool { return f.Path == backup }) {
		return "", fmt.Errorf("%s is no backup of the machine's database", backup)
	}
	path, err := b.dirs.MachineDatabase()
	if err != nil {
		return "", err
	}
	return store.Restore(ctx, backup, path, time.Now())
}

// Copy backs db up into folder under name, keeping the newest keep.
func (databases) Copy(ctx context.Context, db io.Closer, folder, name string, keep int) (string, error) {
	b, ok := db.(store.Backer)
	if !ok {
		return "", fmt.Errorf("%s's database is of a kind that is not backed up", name)
	}
	return store.BackupInto(ctx, b, folder, name, time.Now(), keep)
}

// Last is the newest backup of name in folder and when it was taken, both
// zero where there is none, or no folder yet.
func (databases) Last(folder, name string) (string, time.Time, error) {
	found, err := store.Backups(folder, name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(found) == 0) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return found[0].Path, found[0].At, nil
}

// Restore puts backup, which must be one of the fleet name's own, in the
// place of its closed database, and writes the gap in its ledger. The name ""
// is the machine's database, which holds no ledger.
func (b databases) Restore(ctx context.Context, name, backup string) (string, error) {
	if name == "" {
		return b.restoreMachine(ctx, backup)
	}
	found, err := store.Backups(filepath.Dir(backup), "fleet-"+name)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(found, func(f store.BackupFile) bool { return f.Path == backup })
	if i < 0 {
		return "", fmt.Errorf("%s is no backup of the fleet %s", backup, name)
	}
	path, err := b.dirs.FleetDatabase(name)
	if err != nil {
		return "", err
	}
	kept, err := store.Restore(ctx, backup, path, time.Now())
	if err != nil {
		return kept, err
	}
	if err := writeGap(ctx, path, name, found[i].At); err != nil {
		return kept, fmt.Errorf("restored, the replaced database kept at %s, but the ledger has no line for the gap: %w", kept, err)
	}
	return kept, nil
}

// writeGap adds to the ledger of the closed database at path, restored from a
// backup taken at taken, one line on this machine's chain that says so.
func writeGap(ctx context.Context, path, project string, taken time.Time) (err error) {
	db, err := store.OpenWriter(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	machine := event.LocalMachine()
	head, err := db.Head(ctx, machine)
	if err != nil {
		return err
	}
	b, err := ledger.Next(head, ledger.Line{Machine: machine, At: time.Now().UTC(), Project: project, Action: ledger.Gap, By: "engine",
		Reason: "restored from the backup of " + taken.UTC().Format(time.RFC3339) + ": what was written since is not in this record"})
	if err != nil {
		return err
	}
	_, err = db.Append(ctx, b)
	return err
}

// exporter is a database that exports itself to Parquet: a fleet's writer.
type exporter interface {
	Export(ctx context.Context, name string) (string, store.Manifest, error)
}

// Export writes db's tables to Parquet in a new folder name beside it, then
// checks the folder against its sum and answers the manifest the check
// read, which must be the one written.
func (databases) Export(ctx context.Context, db process.FleetDatabase, name string) (spec.EngineExported, error) {
	e, ok := db.(exporter)
	if !ok {
		return spec.EngineExported{}, fmt.Errorf("a database of the kind %T is not exported", db)
	}
	dir, wrote, err := e.Export(ctx, name)
	if err != nil {
		return spec.EngineExported{}, err
	}
	checked, err := store.CheckExport(dir)
	if err != nil {
		return spec.EngineExported{}, err
	}
	if !slices.Equal(checked.Tables, wrote.Tables) {
		return spec.EngineExported{}, fmt.Errorf("the export at %s reads back another manifest than the one written", dir)
	}
	out := spec.EngineExported{Folder: dir}
	for _, t := range checked.Tables {
		out.Tables = append(out.Tables, spec.ExportedTable{Name: t.Name, File: t.File, Rows: t.Rows})
	}
	return out, nil
}
