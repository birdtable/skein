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
	if measureRole() {
		return
	}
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
	spec.NotYet(t, fresh, "Subscribe", "Replicate")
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

// Nothing is fetched when skein runs, and no file outside the database's
// folder is read or written. The database opens with the folders it may use
// set to its own, access to anything else off, extensions neither installed
// nor loaded, and its configuration locked, none of it set back by a SET on
// any connection. An INSTALL is refused before it reaches the network or
// the disk, whichever repository or file it names, and so is a LOAD of an
// extension file that is there. JSON and Parquet, built into the driver's
// library, still work inside the folder: a JSON column, a table out to
// Parquet and back, a JSON file read; the same files outside it are refused.
// The test's HOME is its own and empty (testkit.Main), so nothing cached
// from an earlier run can answer for the build.
//
// What it costs when this fails: a statement makes skein fetch code from the
// network, or read or write a file of the machine's it was never meant to.
func TestTheStoreFetchesNothingAndStillReadsJSONAndWritesParquet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.Mkdir(in, 0o700); err != nil {
		t.Fatal(err)
	}
	out := isolate.TempDir(t)
	s := open(t, filepath.Join(in, "fleet.duckdb"))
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

	configLocked(t, other, c, out)
	installsRefused(t, c, in)
	jsonAndParquetInside(t, c, in, out)
	nothingFetched(t, c)
}

// configLocked holds that each of conns reads the lockdown's settings off
// and takes no SET of them, nor of the folders it may use.
func configLocked(t *testing.T, other, c *sql.Conn, out string) {
	t.Helper()
	ctx := t.Context()
	for _, name := range []string{"enable_external_access", "autoinstall_known_extensions", "autoload_known_extensions", "allow_community_extensions"} {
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
	for _, conn := range []*sql.Conn{other, c} {
		if _, err := conn.ExecContext(ctx, "SET allowed_directories = ['"+out+"']"); err == nil {
			t.Error("SET allowed_directories was taken: the configuration is not locked")
		}
	}
}

// installsRefused holds that every INSTALL and LOAD on c is refused by the
// configuration before it reaches the network: the first row names no
// extension there is, so a fetch it makes can only fail; the others name
// real ones, and a file in the database's folder in.
func installsRefused(t *testing.T, c *sql.Conn, in string) {
	t.Helper()
	ext := filepath.Join(in, "x.duckdb_extension")
	if err := os.WriteFile(ext, []byte("not an extension"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSTALL skein_no_such_extension FROM community",
		"INSTALL quack FROM community",
		"INSTALL httpfs",
		"FORCE INSTALL httpfs",
		"INSTALL '" + ext + "'",
		"LOAD httpfs",
		"LOAD '" + ext + "'",
	} {
		_, err := c.ExecContext(t.Context(), q)
		if err == nil || !strings.Contains(err.Error(), "disabled") || !strings.Contains(err.Error(), "configuration") {
			t.Errorf("%s answered %v, want it refused by the configuration", q, err)
		}
		if err != nil && strings.Contains(err.Error(), "HTTP") {
			t.Errorf("%s reached the network: %v", q, err)
		}
	}
}

// jsonAndParquetInside holds that JSON and Parquet work on c inside the
// database's folder in, a JSON column, a table out to Parquet and both
// files read back, and that the same files in out are refused.
func jsonAndParquetInside(t *testing.T, c *sql.Conn, in, out string) {
	t.Helper()
	ctx := t.Context()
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
	pq := filepath.Join(in, "notes.parquet")
	if _, err := c.ExecContext(ctx, `COPY notes TO '`+pq+`' (FORMAT parquet)`); err != nil {
		t.Fatalf("a Parquet export inside the database's folder: %v", err)
	}
	b, err := os.ReadFile(pq)
	if err != nil {
		t.Fatal(err)
	}
	doc := []byte(`{"agent": "builder-2", "turns": 3}` + "\n")
	for _, f := range []struct {
		name string
		b    []byte
	}{{"notes.parquet", b}, {"notes.json", doc}} {
		for _, dir := range []string{in, out} {
			if err := os.WriteFile(filepath.Join(dir, f.name), f.b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, r := range []struct{ read, file string }{{"read_parquet", "notes.parquet"}, {"read_json", "notes.json"}} {
		var n int
		if err := c.QueryRowContext(ctx, `SELECT count(*) FROM `+r.read+`('`+filepath.Join(in, r.file)+`')`).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s inside the database's folder read %d rows (%v), want 1", r.read, n, err)
		}
		err := c.QueryRowContext(ctx, `SELECT count(*) FROM `+r.read+`('`+filepath.Join(out, r.file)+`')`).Scan(&n)
		if err == nil || !strings.Contains(err.Error(), "disabled by configuration") {
			t.Errorf("%s outside the database's folder answered %v, want it refused", r.read, err)
		}
	}
}

// nothingFetched holds that a read over https on c is refused before the
// network, and that nothing was installed: the extensions' folder in the
// test's own HOME was never made.
func nothingFetched(t *testing.T, c *sql.Conn) {
	t.Helper()
	_, err := c.ExecContext(t.Context(), `SELECT * FROM read_csv('https://example.com/a.csv')`)
	if err == nil || strings.Contains(err.Error(), "HTTP") {
		t.Errorf("a read over https answered %v, want it refused before the network", err)
	}
	// Nothing was installed: the extensions' folder in the test's own HOME
	// was never made.
	home, err := os.UserHomeDir() //nolint:forbidigo // DuckDB keeps its extensions under the process's HOME, which is no skein folder
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".duckdb")); !os.IsNotExist(err) {
		t.Errorf("%s is there (%v): an extension was fetched or installed", filepath.Join(home, ".duckdb"), err)
	}
}
