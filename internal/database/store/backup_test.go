//go:build cgo

package store

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// backupBeside is where the child killed inside a backup backs its database
// up to.
func backupBeside(database string) string {
	return filepath.Join(filepath.Dir(database), "backup.duckdb")
}

// A stopInside gives its reader's first bytes, and at the next read, with
// them written to the backup's temporary file, prints killMarker and waits
// to be killed.
type stopInside struct {
	t     *testing.T
	r     io.Reader
	reads int
}

func (s *stopInside) Read(p []byte) (int, error) {
	if s.reads++; s.reads > 1 {
		killHere(s.t, "in-a-backup")
		<-s.t.Context().Done()
		return 0, s.t.Context().Err()
	}
	return s.r.Read(p[:min(len(p), 512)])
}

// shape is every table, view, sequence, index and constraint of the database
// at path, and how many rows each table holds, read without making anything
// that is not there.
func shape(t *testing.T, path string) []string {
	t.Helper()
	db, err := connect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	texts := func(query string) []string {
		rows, err := db.QueryContext(t.Context(), query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		defer func() { _ = rows.Close() }()
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := texts(`SELECT s FROM (
		SELECT 'table ' || sql AS s FROM duckdb_tables() WHERE database_name = current_database()
		UNION ALL SELECT 'view ' || sql FROM duckdb_views() WHERE database_name = current_database() AND NOT internal
		UNION ALL SELECT 'sequence ' || sequence_name FROM duckdb_sequences() WHERE database_name = current_database()
		UNION ALL SELECT 'index ' || sql FROM duckdb_indexes() WHERE database_name = current_database()
		UNION ALL SELECT 'constraint ' || table_name || ' ' || constraint_text FROM duckdb_constraints() WHERE database_name = current_database()
	) ORDER BY s`)
	if len(got) == 0 {
		t.Fatalf("%s holds no table", path)
	}
	for _, name := range texts(`SELECT table_name FROM duckdb_tables() WHERE database_name = current_database() ORDER BY table_name`) {
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM "`+name+`"`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, "rows of "+name+" "+strconv.Itoa(n))
	}
	return got
}

// onlyThe fails t when a part of a backup of database is left beside it.
func onlyThe(t *testing.T, database string) {
	t.Helper()
	found, err := filepath.Glob(database + partSuffix + "*")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 0 {
		t.Errorf("the backup left %q in the database's folder", found)
	}
}

// A fleet's backup and the machine's are each one file that opens and holds
// the tables, views, constraints and rows of its database, readable by its
// owner alone, with the database still taking writes. A name already taken
// is refused and left as it was.
//
// What it costs when this fails: the file a person restores from is missing
// a table or its rows, or an older backup is written over.
func TestABackupIsOneFileHoldingTheWholeDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := paths.Dirs{State: isolate.TempDir(t)}
	out := isolate.TempDir(t)

	w, err := OpenFleetWriter(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if err := w.Put(ctx, committedFacts(), "a", "3"); err != nil {
		t.Fatal(err)
	}
	m, err := OpenMachine(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	// The machine's database has no table of its own yet: one stands in.
	if _, err := m.db.ExecContext(ctx, `CREATE TABLE seen (name VARCHAR PRIMARY KEY); INSERT INTO seen VALUES ('box')`); err != nil {
		t.Fatal(err)
	}

	fleet, err := d.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	machine, err := d.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	copies := map[string]string{fleet: filepath.Join(out, "acme.duckdb"), machine: filepath.Join(out, "machine's.duckdb")}
	if err := w.Backup(ctx, copies[fleet]); err != nil {
		t.Fatal(err)
	}
	if err := m.Backup(ctx, copies[machine]); err != nil {
		t.Fatal(err)
	}
	onlyThe(t, fleet)
	onlyThe(t, machine)
	if err := w.Put(ctx, nil, "b", "1"); err != nil {
		t.Errorf("the database takes no write after its backup: %v", err)
	}

	first, err := os.ReadFile(copies[fleet])
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Backup(ctx, copies[fleet]); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a backup over a taken name: %v, want fs.ErrExist", err)
	}
	if again, err := os.ReadFile(copies[fleet]); err != nil || !slices.Equal(first, again) {
		t.Errorf("the refused backup changed the file there (%v)", err)
	}
	if err := errors.Join(w.Close(), m.Close()); err != nil {
		t.Fatal(err)
	}
	if err := w.Backup(ctx, filepath.Join(out, "late.duckdb")); !errors.Is(err, ErrClosed) {
		t.Errorf("a backup after Close: %v, want ErrClosed", err)
	}
	for database, copied := range copies {
		if info, err := os.Stat(copied); err != nil || info.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s is not its owner's alone: %v %v", copied, info, err)
		}
		held, want := shape(t, copied), shape(t, database)
		if database == fleet {
			// The one cursor written after the backup.
			want = slices.DeleteFunc(want, func(s string) bool { return s == "rows of cursors 2" })
			held = slices.DeleteFunc(held, func(s string) bool { return s == "rows of cursors 1" })
		}
		if !slices.Equal(held, want) {
			t.Errorf("the backup of %s holds\n%q\nthe database holds\n%q", database, held, want)
		}
	}
}

// A backup taken while 1,000 writes go on restores to one whole state: each
// Put is two facts and its cursor, and the restored database has both facts
// of every Put its cursor names and nothing of a later one. The backup
// begins after the first hundred, so its snapshot is taken between two
// writes of many, and ends only once the 1,000 are committed.
//
// What it costs when this fails: a backup made while agents run holds half a
// round, or cannot be made until they stop.
func TestABackupWhileWritesGoOnRestoresToWholeWritesAlone(t *testing.T) {
	t.Parallel()
	const before, during = 100, 1000
	ctx := t.Context()
	dir := isolate.TempDir(t)
	path, copied := filepath.Join(dir, "record.duckdb"), filepath.Join(dir, "copy.duckdb")
	w, err := OpenWriter(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	put := func(i int) error {
		at := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Second)
		n := strconv.Itoa(i)
		return w.Put(ctx, []spec.Fact{
			{Entity: "hub", Field: "round", Value: n, Source: "a", At: at},
			{Entity: "builder-2", Field: "round", Value: n, Source: "a", At: at},
		}, "a", n)
	}
	if err := put(1); err != nil {
		t.Fatal(err)
	}
	begun, made, stopped := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	stop := make(chan struct{})
	w.reading = func(r io.Reader) io.Reader { // the copy is made, the backup not yet written
		<-made
		return r
	}
	go func() {
		// where a write fails, neither the backup nor its end waits for the rest
		reached := map[int]func(){before: sync.OnceFunc(func() { close(begun) }), before + during: sync.OnceFunc(func() { close(made) })}
		defer func() {
			for _, tell := range reached {
				tell()
			}
		}()
		for i := 2; ; i++ {
			if err := put(i); err != nil {
				stopped <- err
				return
			}
			if tell := reached[i]; tell != nil {
				tell()
			}
			select {
			case <-stop:
				stopped <- nil
				return
			default:
			}
		}
	}()
	<-begun
	berr := w.Backup(ctx, copied)
	close(stop)
	if err := errors.Join(berr, <-stopped, w.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, copied, path, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	db, err := connect(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var facts, round int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM facts), (SELECT cursor::INT FROM cursors WHERE source = 'a')`).
		Scan(&facts, &round); err != nil {
		t.Fatal(err)
	}
	if round < before || facts != 2*round {
		t.Errorf("the restored database holds %d facts and cursor %d, want two facts for each write it names, and the %d made before it", facts, round, before)
	}
}

// A Writer killed with part of its backup written leaves no file at the
// backup's name; the database opens, and the next backup is made, with the
// part the killed one left removed.
//
// What it costs when this fails: a person restores from half a file, or
// after one crash no backup is ever made again.
func TestAKilledBackupLeavesNoFileAndTheNextOneIsMade(t *testing.T) {
	t.Parallel()
	database := filepath.Join(isolate.TempDir(t), "record.duckdb")
	if said := killAt(t, "in-a-backup", database); !strings.Contains(said, killMarker+" in-a-backup") {
		t.Fatalf("the child was killed somewhere else:\n%s", said)
	}

	dest := backupBeside(database)
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the killed backup left something at its name: %v", err)
	}
	if _, err := os.Stat(database + partSuffix); err != nil {
		t.Fatalf("the child was killed with no part file, so this proves nothing: %v", err)
	}
	w, err := OpenWriter(t.Context(), database)
	if err != nil {
		t.Fatalf("the database the killed writer left does not open: %v", err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if err := w.Backup(t.Context(), dest); err != nil {
		t.Fatalf("the backup after a killed one: %v", err)
	}
	onlyThe(t, database)
	if got := shape(t, dest); !slices.Contains(got, "rows of facts "+strconv.Itoa(len(committedFacts()))) {
		t.Errorf("the backup holds %q, want the %d facts committed", got, len(committedFacts()))
	}
}
