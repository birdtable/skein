//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/duckdb/duckdb-go/v2"
)

// A new row is one whose key is nearly always new: the row of a message, and
// of an event. ON CONFLICT DO NOTHING has DuckDB build a hash table of the
// statement's own rows each time it runs, which for one row was most of what
// the row cost. So a write's first try puts the row by a plain INSERT, and a
// row already held, a message or an event sent again, breaks its key: the
// transaction is rolled back and the write made again (commit), by the
// statement that leaves a held row as it is.

// firstTryKey is the context key of a write's first try. A ctx without it is
// a second try's, or one no commit makes again.
type firstTryKey struct{}

// firstTry is ctx, saying the writes it is given to are made again should a
// new row be refused.
func firstTry(ctx context.Context) context.Context {
	return context.WithValue(ctx, firstTryKey{}, true)
}

// errNotNew is a first try's new row the record refused, for its key or for a
// check. It names no spec.ErrRefusedRow, since only the second try can say
// whether the row is refused or held.
var errNotNew = errors.New("a new row was refused, and its write is to be made again")

// putNew runs plain, a new row's INSERT, in a first try, and again, the same
// one leaving a held row as it is, in any other.
func putNew(ctx context.Context, tx *sql.Tx, plain, again string, args ...any) (sql.Result, error) {
	if ctx.Value(firstTryKey{}) == nil {
		return tx.ExecContext(ctx, again, args...)
	}
	res, err := tx.ExecContext(ctx, plain, args...)
	var de *duckdb.Error
	if errors.As(err, &de) && de.Type == duckdb.ErrorTypeConstraint {
		return nil, fmt.Errorf("%w: %v", errNotNew, err) //nolint:errorlint // its type would have the caller take the row for a refused one
	}
	return res, err
}
