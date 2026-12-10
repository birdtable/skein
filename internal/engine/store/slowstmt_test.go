//go:build cgo

package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A statement that runs past the limit is told by its text, on one line,
// whether it reads or writes; one under the limit is not, and nothing is told
// once the teller is taken away.
//
// What it costs when this fails: a slow write line names the store function
// that queued it but not the statement that took the time, and a read that
// takes seconds of the database's threads leaves no line at all.
func TestAStatementThatRunsLongIsToldByItsText(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	var mu sync.Mutex
	var told []string
	w.TellSlowStatements(func(stmt string, took time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, stmt)
	})
	saw := func(stmt string) bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(told, stmt)
	}
	ctx := t.Context()
	read := func(q string) {
		var n int
		if err := w.s.db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
	}
	write := func(q string) {
		if err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error { _, err := tx.ExecContext(ctx, q); return err }); err != nil {
			t.Fatal(err)
		}
	}

	w.s.hot.after.Store(int64(time.Hour))
	read("SELECT 1 AS under_the_limit")
	if saw("SELECT 1 AS under_the_limit") {
		t.Error("a statement under the limit was told")
	}

	w.s.hot.after.Store(1) // every statement is past a nanosecond
	read("SELECT 2\n\t\tAS  a_read")
	write("CREATE TABLE a_write (x INTEGER)")
	for _, want := range []string{"SELECT 2 AS a_read", "CREATE TABLE a_write (x INTEGER)"} {
		if !saw(want) {
			t.Errorf("%q past the limit was not told; told %q", want, told)
		}
	}
	long := "SELECT 3 AS " + strings.Repeat("x", 300)
	read(long)
	if !saw(statementLine(long)) || len(statementLine(long)) > statementLineMax+len("…") {
		t.Errorf("a long statement was not told cut at %d; told %q", statementLineMax, told)
	}

	w.TellSlowStatements(nil)
	read("SELECT 4 AS after_nil")
	if saw("SELECT 4 AS after_nil") {
		t.Error("a statement was told after the teller was taken away")
	}
}
