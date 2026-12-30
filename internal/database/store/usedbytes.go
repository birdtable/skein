//go:build cgo

package store

import (
	"context"
	"fmt"
)

// UsedBytes is spec.UsedSizer's: the bytes the database's used blocks hold,
// which fall as soon as a delete is checkpointed, where its file's size
// falls only once it is compacted.
func (w *Writer) UsedBytes(ctx context.Context) (int64, error) {
	var n int64
	if err := w.s.db.QueryRowContext(ctx, `SELECT block_size * used_blocks FROM pragma_database_size() WHERE database_name = current_database()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("read the database's used bytes: %w", err)
	}
	return n, nil
}
