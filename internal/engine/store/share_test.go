//go:build cgo

package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Every database the store opens, a fleet's, the machine's and one in
// memory, runs on its share of the machine: two threads, and its memory
// bound, 128 MiB for the machine's and 256 MiB for any other, on each
// connection of its pool, and no SET gives it more.
//
// What it costs when this fails: each database takes DuckDB's defaults, a
// thread per core and most of the machine's memory, or a bound far above
// what it holds, so the Engine's databases together may take the cores and
// the memory the agents need.
func TestEveryDatabaseRunsOnItsShare(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := paths.Dirs{State: isolate.TempDir(t)}
	fleet, err := OpenFleet(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fleet.Close() })
	machine, err := OpenMachine(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machine.Close() })
	scratch, err := Open(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = scratch.Close() })

	type bounded struct {
		db   *sql.DB
		want string
	}
	for name, b := range map[string]bounded{
		"acme's":            {fleet.db, readBack(t, fleetMemory)},
		"the machine's":     {machine.db, readBack(t, machineMemory)},
		"the one in memory": {scratch.db, readBack(t, fleetMemory)},
	} {
		db, want := b.db, b.want
		for i := range 2 { // the pool's first connection and one beside it
			c, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			var threads int64
			var memory string
			if err := c.QueryRowContext(ctx, "SELECT current_setting('threads'), current_setting('memory_limit')").Scan(&threads, &memory); err != nil {
				t.Fatalf("%s database: %v", name, err)
			}
			if threads != dbThreads || memory != want {
				t.Errorf("%s database, connection %d: threads %d and memory_limit %s, want %d and %s", name, i+1, threads, memory, dbThreads, want)
			}
			for _, set := range []string{"SET threads = 8", "SET memory_limit = '8GB'"} {
				if _, err := c.ExecContext(ctx, set); err == nil {
					t.Errorf("%s database took %q: its share is not locked", name, set)
				}
			}
		}
	}
}

// readBack is memory as DuckDB reads it back, which it writes in its own
// units: asked of a database of DuckDB's defaults, so the test holds the
// setting, not DuckDB's way of printing it.
func readBack(t *testing.T, memory string) string {
	t.Helper()
	db, err := sql.Open("duckdb", "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var got string
	if _, err := db.ExecContext(t.Context(), "SET memory_limit = '"+memory+"'"); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), "SELECT current_setting('memory_limit')").Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}
