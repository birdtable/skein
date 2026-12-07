//go:build cgo

package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// hasDatabase is whether this build opens its databases: DuckDB needs cgo.
const hasDatabase = true

// databases opens the engine's databases in skein's state folder: the
// machine's, and each fleet's through its one writer.
type databases struct{ dirs paths.Dirs }

func (b databases) Machine(ctx context.Context) (io.Closer, error) {
	return store.OpenMachine(ctx, b.dirs)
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
