//go:build cgo

package store

import (
	"context"
	"fmt"

	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.DatabaseSchemaReader = (*Writer)(nil)

// DatabaseSchema is spec.DatabaseSchemaReader's, in one statement, so the
// version and the counts are of one moment.
func (w *Writer) DatabaseSchema(ctx context.Context) (spec.DatabaseSchema, error) {
	var s spec.DatabaseSchema
	err := w.s.db.QueryRowContext(ctx, `SELECT (SELECT COALESCE(MAX(version), 0) FROM `+migrate.Table+`),
		COUNT(*) FILTER (table_type = 'BASE TABLE'), COUNT(*) FILTER (table_type = 'VIEW')
		FROM information_schema.tables WHERE table_catalog = current_database() AND table_schema = 'main'`).
		Scan(&s.Version, &s.Tables, &s.Views)
	if err != nil {
		return spec.DatabaseSchema{}, fmt.Errorf("read the record's version and tables: %w", err)
	}
	return s, nil
}
