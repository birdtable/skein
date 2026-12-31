//go:build cgo

package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/treesum"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// exported is a database holding two facts and one claim, exported once.
func exported(t *testing.T) (*Writer, string, Manifest) {
	t.Helper()
	w, err := OpenWriter(t.Context(), filepath.Join(isolate.TempDir(t), "it's.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	if err := w.Put(t.Context(), []spec.Fact{
		{Entity: "hub", Field: "state", Value: "idle", Source: "hooks", At: at},
		{Entity: "builder-2", Field: "state", Value: "busy", Source: "hooks", At: at},
	}, "hooks", "2"); err != nil {
		t.Fatal(err)
	}
	if err := w.Claim(t.Context(), "hub", "ticket", "42", "hub", 1); err != nil {
		t.Fatal(err)
	}
	dir, m, err := w.Export(t.Context(), "first")
	if err != nil {
		t.Fatal(err)
	}
	return w, dir, m
}

// An export holds every table but the name of the copy it was made from, and read_parquet reads each file back with
// the rows the manifest counts.
//
// What it costs when this fails: a person is handed files that are not the
// record, with a manifest that says they are.
func TestAnExportReadsBack(t *testing.T) {
	t.Parallel()
	w, dir, m := exported(t)
	got := map[string]int64{}
	for _, tb := range m.Tables {
		got[tb.Name] = tb.Rows
		var n int64
		file := strings.ReplaceAll(filepath.Join(dir, dataFolder, tb.File), "'", "''")
		if err := w.s.db.QueryRowContext(t.Context(), "SELECT count(*) FROM read_parquet('"+file+"')").Scan(&n); err != nil {
			t.Fatalf("read %s back: %v", tb.File, err)
		}
		if n != tb.Rows {
			t.Errorf("%s holds %d rows, the manifest says %d", tb.File, n, tb.Rows)
		}
	}
	if _, ok := got[copyTable]; ok {
		t.Errorf("the export holds %s, and what is made from it is another copy", copyTable)
	}
	seeded := map[string]int64{"facts": 2, "claims": 1, "cursors": 1}
	for name, n := range seeded {
		if got[name] != n {
			t.Errorf("the manifest counts %v, want facts 2, claims 1, cursors 1", got)
			break
		}
	}
	// Every other table the database makes is exported too, empty.
	for name, n := range got {
		if _, ok := seeded[name]; !ok && n != 0 {
			t.Errorf("the manifest counts %d rows of %s, which the test never wrote", n, name)
		}
	}
	var value string
	facts := strings.ReplaceAll(filepath.Join(dir, dataFolder, "facts.parquet"), "'", "''")
	if err := w.s.db.QueryRowContext(t.Context(), "SELECT value FROM read_parquet('"+facts+"') WHERE entity = 'builder-2'").Scan(&value); err != nil || value != "busy" {
		t.Errorf("builder-2's fact reads back as %q (%v), want busy", value, err)
	}
	checked, err := CheckExport(dir)
	if err != nil || len(checked.Tables) != len(m.Tables) {
		t.Errorf("the check of an untouched export answers %v (%v), want the manifest %v", checked, err, m)
	}
}

// A data file changed, added or gone fails the check, and so does an edited
// row count in the manifest.
//
// What it costs when this fails: an export altered after it was written
// passes as the record's.
func TestAChangedExportFailsItsCheck(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(data string) error{
		"a table's file changed": func(data string) error {
			f, err := os.OpenFile(filepath.Join(data, "facts.parquet"), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				return err
			}
			_, err = f.WriteString("x")
			return errors.Join(err, f.Close())
		},
		"a row count edited": func(data string) error {
			p := filepath.Join(data, manifestFile)
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(p, []byte(strings.Replace(string(b), `"rows": 2`, `"rows": 3`, 1)), 0o600)
		},
		"a file added": func(data string) error {
			return os.WriteFile(filepath.Join(data, "more.parquet"), []byte("x"), 0o600)
		},
		"a file gone": func(data string) error { return os.Remove(filepath.Join(data, "claims.parquet")) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, dir, _ := exported(t)
			if err := change(filepath.Join(dir, dataFolder)); err != nil {
				t.Fatal(err)
			}
			if _, err := CheckExport(dir); !errors.Is(err, treesum.ErrDiffers) {
				t.Errorf("the check answers %v, want %v", err, treesum.ErrDiffers)
			}
		})
	}
}

// An export refuses a name that holds a path and is not a full one, a name
// already taken and a database in memory, and one that fails leaves no
// folder; a full path is the folder it goes to.
//
// What it costs when this fails: an export writes over an earlier one, or
// outside the exports folder, or half an export stays and looks like one.
func TestAnExportRefusesAndLeavesNoHalf(t *testing.T) {
	t.Parallel()
	w, dir, _ := exported(t)
	for _, name := range []string{"", ".", "..", "a/b", filepath.Dir(dir) + string(filepath.Separator) + ".." + string(filepath.Separator) + "abs"} {
		if _, _, err := w.Export(t.Context(), name); err == nil {
			t.Errorf("export to %q is not refused", name)
		}
	}
	full := filepath.Join(isolate.TempDir(t), "out", "acme-1")
	if at, _, err := w.Export(t.Context(), full); err != nil || at != full {
		t.Errorf("an export to a full path went to %q: %v", at, err)
	} else if _, err := CheckExport(full); err != nil {
		t.Errorf("the export at a full path: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(dir), awayPart)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the part beside the database: %v, want it gone", err)
	}
	if _, _, err := w.Export(t.Context(), full); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second export to a full path answers %v, want %v", err, fs.ErrExist)
	}
	if _, _, err := w.Export(t.Context(), "first"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second export to first answers %v, want %v", err, fs.ErrExist)
	}
	if _, err := CheckExport(dir); err != nil {
		t.Errorf("the first export after the refusals: %v", err)
	}

	// A table whose file would sit in a folder that is not there.
	exec(t, w.s.db, `CREATE TABLE "no/such" (n INTEGER)`)
	if _, _, err := w.Export(t.Context(), "second"); err == nil {
		t.Error("an export of a table it cannot write answers no error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "second")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the failed export's folder: %v, want it gone", err)
	}

	mem, err := Open(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mem.Close() }()
	if _, _, err := mem.Export(t.Context(), "first"); err == nil {
		t.Error("an export of a database in memory is not refused")
	}
}

// An export's sum lists its files by a path with a /, whatever system wrote
// it, so the check on a Mac reads an export a Windows PC wrote, and an old
// one on a Mac's disk still checks.
//
// What it costs when this fails: an export copied to another machine fails
// its check there, and reads as altered when it is whole.
func TestAnExportsSumNamesItsFilesTheSameOnEverySystem(t *testing.T) {
	t.Parallel()
	_, dir, m := exported(t)
	if len(m.Tables) == 0 {
		t.Fatal("the export holds no table, so the listing proves nothing")
	}
	b, err := os.ReadFile(filepath.Join(dir, sumFile))
	if err != nil {
		t.Fatal(err)
	}
	var sum exportSum
	if err := json.Unmarshal(b, &sum); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sum.Listing, `\`) || !strings.Contains(sum.Listing, "\t"+manifestFile+"\t") || !strings.Contains(sum.Listing, "\tfacts.parquet\t") {
		t.Errorf("the listing is not the files of data, each by its name alone:\n%s", sum.Listing)
	}
}
