//go:build cgo

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/paths"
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
