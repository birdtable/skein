//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The sizes of the large table: the rows DuckDB makes in one write, the
// facts one Put hands the writer row by row, and the page Query reads them
// in.
const (
	manyRows  = 300_000
	manyFacts = 1_000
	manyPage  = 25_000
)

// A database file holding manyRows facts, made by DuckDB's range() in one
// write, and manyFacts more from one Put, answers Query page by page:
// every row once, in the order the store took them, the pages chained by
// their cursors to the last, and a filter reads one source's rows whole.
//
// What it costs when this fails: a fleet's record past a few rows reads
// short, twice or out of order, and the views built on it with it.
func TestTheStoreAnswersAManyRowTableWhole(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenWriter(ctx, filepath.Join(isolate.TempDir(t), "record.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO facts (entity, field, value, source, read_at)
			SELECT 'agent-' || (i % 50), 'seen', i::VARCHAR, 'range', TIMESTAMP '2026-12-07 06:00:00' + to_microseconds(i)
			FROM range(?) t(i)`, manyRows)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 7, 0, 0, 0, time.UTC)
	facts := make([]spec.Fact, manyFacts)
	for i := range facts {
		facts[i] = spec.Fact{Entity: fmt.Sprintf("agent-%d", i%50), Field: "seen", Value: strconv.Itoa(i), Source: "put", At: at.Add(time.Duration(i) * time.Microsecond)}
	}
	if err := w.Put(ctx, facts, "put", strconv.Itoa(manyFacts)); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		filter map[string]string
		want   int
	}{{nil, manyRows + manyFacts}, {map[string]string{"source": "put"}, manyFacts}} {
		seen, pages, last := map[string]bool{}, 0, int64(0)
		for page := (spec.Page{Limit: manyPage}); ; pages++ {
			rows, err := w.Query(ctx, spec.ViewFacts, c.filter, page)
			if err != nil {
				t.Fatalf("filter %v, page %d: %v", c.filter, pages, err)
			}
			for _, r := range rows.Rows {
				key := r[3] + "/" + r[2]
				if seen[key] {
					t.Fatalf("filter %v: %s read twice", c.filter, key)
				}
				seen[key] = true
			}
			if rows.Next == "" {
				break
			}
			next, err := strconv.ParseInt(rows.Next, 10, 64)
			if err != nil || next <= last || len(rows.Rows) != manyPage {
				t.Fatalf("filter %v, page %d: next %q after %d with %d rows", c.filter, pages, rows.Next, last, len(rows.Rows))
			}
			last, page.Cursor = next, rows.Next
		}
		if len(seen) != c.want || pages != (c.want-1)/manyPage {
			t.Errorf("filter %v: %d rows in %d pages after the first, want %d in %d", c.filter, len(seen), pages, c.want, (c.want-1)/manyPage)
		}
	}
}
