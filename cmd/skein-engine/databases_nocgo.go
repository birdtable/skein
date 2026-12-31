//go:build !cgo

package main

import (
	"context"
	"errors"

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

// upkeeper keeps no file: a build with no database has none to back up.
type upkeeper struct{}

// Size is of no file: the engine does not start.
func (upkeeper) Size(string) (int64, error) { return 0, errNoCgo }

func upkeepOf(paths.Dirs, string) upkeeper { return upkeeper{} }
