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
	"time"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// hasDatabase is whether this build opens its databases: DuckDB needs cgo.
const hasDatabase = true

// databases opens the engine's databases in skein's state folder: the
// machine's and each fleet's, each through its one writer.
type databases struct{ dirs paths.Dirs }

func (b databases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	return store.OpenMachineWriter(ctx, b.dirs)
}

func (b databases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	return store.OpenFleetWriter(ctx, b.dirs, name)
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
// place of its closed database.
func (b databases) Restore(ctx context.Context, name, backup string) (string, error) {
	found, err := store.Backups(filepath.Dir(backup), "fleet-"+name)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(found, func(f store.BackupFile) bool { return f.Path == backup }) {
		return "", fmt.Errorf("%s is no backup of the fleet %s", backup, name)
	}
	path, err := b.dirs.FleetDatabase(name)
	if err != nil {
		return "", err
	}
	return store.Restore(ctx, backup, path, time.Now())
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
