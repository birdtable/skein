//go:build !cgo

package main

import (
	"context"
	"errors"
	"io"

	"github.com/birdtable/skein/internal/database/upkeep"
)

var errNoCgo = errors.New("this skein-database was built without cgo, and its database, DuckDB, needs it")

// Open refuses: DuckDB needs cgo.
func (databases) Open(context.Context, string) (io.Closer, error) { return nil, errNoCgo }

// disk is none: a build that opens no database has no file to keep.
func (databases) disk(string) upkeep.Disk { return nil }
