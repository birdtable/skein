//go:build !cgo

package main

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/database/upkeep"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// hasDatabase is whether this build opens its databases: DuckDB needs cgo.
const hasDatabase = false

// errNoCgo is every open of a build without cgo.
var errNoCgo = errors.New("this skein-engine was built without cgo, and its database, DuckDB, needs it")

// databases refuses every open: built without cgo, the engine has no
// database, so it does not start.
type databases struct{ dirs paths.Dirs }

func (databases) Machine(context.Context) (process.MachineDatabase, error) {
	return nil, errNoCgo
}

func (databases) Has(string) (bool, error) { return false, errNoCgo }

func (databases) Fleet(context.Context, string) (process.FleetDatabase, error) {
	return nil, errNoCgo
}

// upkeepOf is none: a build with no database has no file to keep.
func upkeepOf(paths.Dirs, string) upkeep.Disk { return nil }
