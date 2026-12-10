//go:build cgo

package store

import (
	"context"
	"fmt"
)

// Memory is the database's memory_limit as DuckDB says it ("256.0 MiB"), and
// the bytes DuckDB's own count (duckdb_memory) says it holds now: what the
// Engine's memory budget is held to (#4787's TestTwentyFleetsStayUnderTheBudget).
func (w *Writer) Memory(ctx context.Context) (limit string, used int64, err error) {
	row := w.s.db.QueryRowContext(ctx, "SELECT current_setting('memory_limit'), (SELECT coalesce(sum(memory_usage_bytes), 0) FROM duckdb_memory())")
	if err := row.Scan(&limit, &used); err != nil {
		return "", 0, fmt.Errorf("the database's memory can't be read: %w", err)
	}
	return limit, used, nil
}
