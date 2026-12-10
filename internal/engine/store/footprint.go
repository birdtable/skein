//go:build cgo

package store

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Footprint is what DuckDB holds of the database: the bytes in memory and
// in temporary storage of each of its memory tags that holds any, largest
// first (duckdb_memory()), and its temporary files, how many and their
// bytes (duckdb_temporary_files()). It reads through a connection of the
// pool, as any read does, never on the writer's goroutine: the one writer
// stays the one writer (TestTheRecordHasOneWriter).
func (w *Writer) Footprint(ctx context.Context) (m spec.DatabaseMemory, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT tag, memory_usage_bytes, temporary_storage_bytes
		FROM duckdb_memory()
		WHERE memory_usage_bytes > 0 OR temporary_storage_bytes > 0
		ORDER BY memory_usage_bytes DESC, tag`)
	if err != nil {
		return m, fmt.Errorf("read the database's memory: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var t spec.MemoryTag
		if err := rows.Scan(&t.Tag, &t.Bytes, &t.TempBytes); err != nil {
			return m, fmt.Errorf("read the database's memory: %w", err)
		}
		m.Tags = append(m.Tags, t)
	}
	if err := rows.Err(); err != nil {
		return m, fmt.Errorf("read the database's memory: %w", err)
	}
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(size), 0) FROM duckdb_temporary_files()`).
		Scan(&m.TempFiles, &m.TempBytes); err != nil {
		return m, fmt.Errorf("read the database's temporary files: %w", err)
	}
	return m, nil
}

// FileSizes is the bytes of the database at path on disk, and of its
// write-ahead log: a log that is not there holds 0 bytes, since DuckDB
// removes it at each checkpoint.
func FileSizes(path string) (file, wal int64, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, 0, err
	}
	w, err := os.Stat(path + ".wal")
	switch {
	case err == nil:
		return fi.Size(), w.Size(), nil
	case errors.Is(err, os.ErrNotExist):
		return fi.Size(), 0, nil
	}
	return fi.Size(), 0, err
}
