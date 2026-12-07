//go:build cgo

package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestTheStoreKeepsTheContract(t *testing.T) {
	t.Parallel()
	// The suite's subtests call this, so a failed Open panics, which names
	// the subtest, rather than failing the parent from inside one.
	fresh := func() spec.Store {
		s, err := Open(t.Context(), "")
		if err != nil {
			panic(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	spec.Suite(t, fresh)
	spec.NotYet(t, fresh, "Append", "Subscribe", "Replicate", "Tombstone")
}

// A file-backed store keeps its rows and each source's cursor across a
// close, and a filter reads the rows whose columns match.
func TestAStoreOnDiskKeepsItsRowsAndCursors(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "record.duckdb")
	ctx := context.Background()
	at := time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC)
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	facts := []spec.Fact{
		{Entity: "acme:hub", Field: "state", Value: "idle", Source: "claude", At: at},
		{Entity: "acme:builder-2", Field: "state", Value: "busy", Source: "claude", At: at},
	}
	if err := s.Put(ctx, facts, "claude", "c1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, nil, "claude", "c2"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = open(t, path)
	got, err := s.Query(ctx, spec.ViewFacts, map[string]string{"entity": "acme:builder-2"}, spec.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 || got.Rows[0][2] != "busy" || got.Next != "" {
		t.Errorf("a filter on entity read %+v, want builder-2's one row", got)
	}
	var cursor string
	if err := s.db.QueryRowContext(ctx, `SELECT cursor FROM cursors WHERE source = 'claude'`).Scan(&cursor); err != nil || cursor != "c2" {
		t.Errorf("claude's cursor after a reopen is %q (%v), want the last Put's c2", cursor, err)
	}
	if _, err := Open(ctx, path+"?autoload_known_extensions=true"); err == nil {
		t.Error("a path carrying its own settings was opened")
	}
	if _, err := s.Query(ctx, spec.ViewFacts, map[string]string{"seq; DROP TABLE facts": "x"}, spec.Page{}); err == nil {
		t.Error("a filter on a column the view does not have answered nil")
	}
}

// Nothing is fetched when skein runs. The database opens with the download
// and the autoload of extensions off and its configuration locked,
// and JSON and Parquet, built into the driver's libraries, still work: a
// JSON column is read and a table goes out to Parquet and back. An
// extension that is not built in is refused, and none is installed from
// outside the build. The test's HOME is its own and empty (testkit.Main),
// so nothing cached from an earlier run can answer for the build.
func TestTheStoreFetchesNothingAndStillReadsJSONAndWritesParquet(t *testing.T) {
	t.Parallel()
	s := open(t, "")
	ctx := context.Background()
	// Two connections held at once: the configuration is the database's,
	// so the second opens under the same lock as the first.
	other, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	c, err := s.db.Conn(ctx)
	if err != nil {
		t.Fatalf("a second connection beside the first: %v", err)
	}
	defer func() { _ = c.Close() }()

	for _, name := range []string{"autoinstall_known_extensions", "autoload_known_extensions"} {
		for _, conn := range []*sql.Conn{other, c} {
			var on bool
			if err := conn.QueryRowContext(ctx, "SELECT current_setting('"+name+"')").Scan(&on); err != nil || on {
				t.Errorf("%s is %v (%v), want false", name, on, err)
			}
			if _, err := conn.ExecContext(ctx, "SET "+name+" = true"); err == nil {
				t.Errorf("SET %s = true was taken: the configuration is not locked", name)
			}
		}
	}

	if _, err := c.ExecContext(ctx, `CREATE TABLE notes (doc JSON)`); err != nil {
		t.Fatalf("a JSON column: %v", err)
	}
	if _, err := c.ExecContext(ctx, `INSERT INTO notes VALUES ('{"agent": "builder-2", "turns": 3}')`); err != nil {
		t.Fatal(err)
	}
	var agent string
	if err := c.QueryRowContext(ctx, `SELECT doc->>'agent' FROM notes`).Scan(&agent); err != nil || agent != "builder-2" {
		t.Errorf("JSON read %q (%v), want builder-2", agent, err)
	}

	out := filepath.Join(isolate.TempDir(t), "notes.parquet")
	if _, err := c.ExecContext(ctx, `COPY notes TO '`+out+`' (FORMAT parquet)`); err != nil {
		t.Fatalf("a Parquet export: %v", err)
	}
	var n int
	if err := c.QueryRowContext(ctx, `SELECT count(*) FROM read_parquet('`+out+`')`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the Parquet file read back %d rows (%v), want 1", n, err)
	}

	// httpfs is not built in: with download and autoload off its first use
	// is refused by name, never fetched.
	_, err = c.ExecContext(ctx, `SELECT * FROM read_csv('https://example.com/a.csv')`)
	if err == nil || !strings.Contains(err.Error(), "httpfs") {
		t.Errorf("a read over https answered %v, want a refusal naming httpfs", err)
	}
	// What was installed outside the build: none, while nothing is fetched.
	fetched, err := c.QueryContext(ctx, `SELECT extension_name FROM duckdb_extensions() WHERE installed AND install_mode <> 'STATICALLY_LINKED'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fetched.Close() }()
	for fetched.Next() {
		var name string
		_ = fetched.Scan(&name)
		t.Errorf("extension %s was installed from outside the build", name)
	}
}
