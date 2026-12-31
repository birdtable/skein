//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.StepsBack = (*Writer)(nil)

// forgetSteps names the table of the steps made, go-sql's migrate.Table, in
// its own text: the rules that keep a fact from being deleted read a
// statement's table there. The table holds no fact.
const forgetSteps = `DELETE FROM migrate_version WHERE version > ?`

// StepBack is spec.StepsBack's: it forgets that the steps after version were
// made, and leaves what they made. The next open by this release makes them
// again, over the tables and columns already there. A database at version or
// before it is left as it is.
func (w *Writer) StepBack(ctx context.Context, version int) error {
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, forgetSteps, version); err != nil {
			return fmt.Errorf("set the record version back to %d: %w", version, err)
		}
		return nil
	})
}
