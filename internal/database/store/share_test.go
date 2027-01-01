//go:build cgo

package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Every database the store opens, a fleet's, the machine's and one in
// memory, runs on its share of the machine: spec's defaults, one thread
// and the machine's bound or a fleet's, or the share it is opened on, with
// no async thread beside it, on each connection of its pool, and no SET
// gives it more.
//
// What it costs when this fails: each database takes DuckDB's defaults, a
// thread per core, four async threads more per core and most of the
// machine's memory, or a bound far above what it holds, so the Engine's
// databases together may take the cores and the memory the agents need.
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
	given := spec.DatabaseShare{Threads: 3, Memory: 40 << 20}
	other, err := OpenFleetOn(ctx, d, "tidy", given)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	otherMachine, err := OpenMachineOn(ctx, paths.Dirs{State: isolate.TempDir(t)}, given)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = otherMachine.Close() })

	type bounded struct {
		db      *sql.DB
		threads int64
		want    string
	}
	for name, b := range map[string]bounded{
		"acme's":                        {fleet.db, spec.DefaultDatabaseThreads, readBack(t, memoryLimit(spec.DefaultFleetDatabaseMemory))},
		"the machine's":                 {machine.db, spec.DefaultDatabaseThreads, readBack(t, memoryLimit(spec.DefaultMachineDatabaseMemory))},
		"the one in memory":             {scratch.db, spec.DefaultDatabaseThreads, readBack(t, memoryLimit(spec.DefaultFleetDatabaseMemory))},
		"tidy's, on a share":            {other.db, 3, readBack(t, "40MiB")},
		"another machine's, on a share": {otherMachine.db, 3, readBack(t, "40MiB")},
	} {
		db, want := b.db, b.want
		for i := range 2 { // the pool's first connection and one beside it
			c, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			var threads, async int64
			var memory string
			var givesBack bool
			if err := c.QueryRowContext(ctx, "SELECT current_setting('threads'), current_setting('async_threads'), current_setting('memory_limit'), current_setting('allocator_background_threads')").Scan(&threads, &async, &memory, &givesBack); err != nil {
				t.Fatalf("%s database: %v", name, err)
			}
			if async != 0 {
				t.Errorf("%s database, connection %d: %d async threads, want none", name, i+1, async)
			}
			if !givesBack {
				t.Errorf("%s database, connection %d: a quiet database keeps the memory it freed", name, i+1)
			}
			if threads != b.threads || memory != want {
				t.Errorf("%s database, connection %d: threads %d and memory_limit %s, want %d and %s", name, i+1, threads, memory, b.threads, want)
			}
			for _, set := range []string{"SET threads = 8", "SET async_threads = 8", "SET memory_limit = '8GB'"} {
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

// testShare is a share of two threads and memory, a size in MiB or GiB as
// DuckDB writes one ("32MiB"), as the tests bound a database before shares.
func testShare(memory string) spec.DatabaseShare {
	for unit, shift := range map[string]int{"MiB": 20, "GiB": 30} {
		if n, ok := strings.CutSuffix(memory, unit); ok {
			v, err := strconv.ParseInt(n, 10, 64)
			if err != nil {
				panic("testShare: " + memory + " is not a size")
			}
			return spec.DatabaseShare{Threads: 2, Memory: v << shift}
		}
	}
	panic("testShare: " + memory + " is in neither MiB nor GiB")
}
