//go:build cgo

package store

import (
	"errors"
	"fmt"

	"github.com/duckdb/duckdb-go/v2"
	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// atBound is err, where DuckDB refused a statement for want of memory, said
// with the bound the database is held to and the machine file's keys that
// raise it, as spec.ErrDatabaseAtBound: the refusal fails the one statement,
// and whoever reads it learns which setting to change. Any other err, or
// nil, is as it is; so is one of a database held to no bound of skein's.
func atBound(err error, bound int64) error {
	var de *duckdb.Error
	if err == nil || bound <= 0 || !errors.As(err, &de) || de.Type != duckdb.ErrorTypeOutOfMemory {
		return err
	}
	return fmt.Errorf("%w of %s: machine.toml's [store] memory raises a fleet's, machine_memory the machine's: %w",
		spec.ErrDatabaseAtBound, humanize.IBytes(uint64(bound)), err)
}
