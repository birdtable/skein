//go:build cgo

package store

import "context"

// TableRows is each table of the database and its count of rows, read in
// one transaction: what the silent budget takes twice, a window apart, to
// say which table a fleet's quiet writes went to.
func (w *Writer) TableRows(ctx context.Context) (map[string]int64, error) {
	return countRows(ctx, w.s.db)
}
