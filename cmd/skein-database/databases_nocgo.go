//go:build !cgo

package main

import (
	"context"
	"errors"
	"io"
)

var errNoCgo = errors.New("this skein-database was built without cgo, and its database, DuckDB, needs it")

// Open refuses: DuckDB needs cgo.
func (databases) Open(context.Context, string) (io.Closer, error) { return nil, errNoCgo }
