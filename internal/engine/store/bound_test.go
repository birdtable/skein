//go:build cgo

package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A statement a database refuses for want of memory fails alone, said with
// the bound the database is held to and the machine file's keys that raise
// it, and the next statement runs: the refusal is the statement's, not the
// database's.
//
// What it costs when this fails: a read past a fleet's bound fails with
// DuckDB's words alone, and a person whose send could not wake an agent
// has no way to learn that a line of machine.toml ends it.
func TestARefusalForWantOfMemoryNamesTheBoundAndTheSetting(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	share := testShare("64MiB")
	set := offline([]string{dir}, share)
	set = slices.Insert(set, 1, "SET temp_directory = ''") // nowhere to spill, so the read can't fit
	path := filepath.Join(dir, "acme.duckdb")
	c, err := newConnector(context.WithoutCancel(t.Context()), path, set)
	if err != nil {
		t.Fatal(err)
	}
	hot := &preparing{inner: c, remake: func() (driver.Connector, error) { return newConnector(t.Context(), path, set) }, open: map[uint64]int{}, bound: share.Memory}
	db := sql.OpenDB(hot)
	t.Cleanup(func() { _ = db.Close() })
	var n int64
	err = db.QueryRowContext(t.Context(), `SELECT count(DISTINCT i::VARCHAR || 'x') FROM range(20000000) r(i)`).Scan(&n)
	if !errors.Is(err, spec.ErrDatabaseAtBound) {
		t.Fatalf("a read past the bound: %v, want ErrDatabaseAtBound", err)
	}
	for _, want := range []string{"64 MiB", "[store] memory", "machine_memory", "Out of Memory"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not name %s", err, want)
		}
	}
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM range(1000)`).Scan(&n); err != nil || n != 1000 {
		t.Errorf("the next read: %d, %v", n, err)
	}
	if got := atBound(errors.New("another failure"), share.Memory); got.Error() != "another failure" || errors.Is(got, spec.ErrDatabaseAtBound) {
		t.Errorf("another failure: %v", got)
	}
}
