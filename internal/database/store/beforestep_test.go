//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// openThrough opens the database at path as a skein whose steps are all does.
func openThrough(t *testing.T, path string, all []migrate.Step) (*sql.DB, *preparing, error) {
	t.Helper()
	return openStepped(t.Context(), path, spec.FleetShare(), len(all), func(ctx context.Context, db *sql.DB) error { return stepThrough(ctx, db, all) })
}

// olderAt is the record version older leaves a database at.
const olderAt = 3

// older makes o's database as a skein whose last step was olderAt left it,
// with o's row in it, and is its path and all of today's steps.
func older(t *testing.T, o opener, d paths.Dirs) (string, []migrate.Step) {
	t.Helper()
	p, err := o.path(d)
	if err != nil {
		t.Fatal(err)
	}
	all, err := steps(o.sc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	db, hot, err := openThrough(t, p, all[:olderAt])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), o.row); err != nil {
		t.Fatal(err)
	}
	if err := closeBounded(p, hot.within(), db); err != nil {
		t.Fatal(err)
	}
	return p, all
}

// copiesOf are the copies kept beside the database at path, by version.
func copiesOf(t *testing.T, path string) []string {
	t.Helper()
	found, err := filepath.Glob(path + beforeStep + "*")
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range found {
		found[i] = strings.TrimPrefix(f, path+beforeStep)
	}
	return found
}

// A new skein's first open of an older skein's database keeps it as it was.
//
// What it costs when this fails: an update changes a person's history with no
// copy of it as it was, so one that goes wrong can't be undone.
func TestAnOlderDatabaseIsCopiedBeforeItsStep(t *testing.T) {
	t.Parallel()
	for _, o := range openers() {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			d := paths.Dirs{State: isolate.TempDir(t)}
			p, all := older(t, o, d)
			if got := copiesOf(t, p); len(got) != 0 {
				t.Fatalf("a database just made has the copies %v, want none", got)
			}
			for range 2 { // the second open has no step to take
				db, err := o.open(t.Context(), d)
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if got := copiesOf(t, p); !slices.Equal(got, []string{"3"}) {
				t.Fatalf("the copies kept are of versions %v, want 3 alone", got)
			}
			for path, want := range map[string]int{p: len(all), p + beforeStep + "3": 3} {
				if v := numberAt(t, path, "SELECT max(version) FROM "+migrate.Table); v != want {
					t.Errorf("%s is at version %d, want %d", filepath.Base(path), v, want)
				}
				if n := numberAt(t, path, o.count); n != 1 {
					t.Errorf("%s holds %d of the older skein's row, want 1", filepath.Base(path), n)
				}
			}
		})
	}
}

// A step that fails after another was made leaves the database at the version
// the older skein wrote, not between the two.
//
// What it costs when this fails: after an update that failed half way, neither
// the new skein nor the old one opens the database.
func TestAStepThatFailsPutsTheDatabaseBack(t *testing.T) {
	t.Parallel()
	for _, o := range openers() {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			d := paths.Dirs{State: isolate.TempDir(t)}
			p, all := older(t, o, d)
			bad := append(slices.Clone(all), migrate.Step{Version: len(all) + 1, Statements: []string{"ALTER TABLE no_such_table ADD COLUMN a BIGINT"}})
			_, _, err := openThrough(t, p, bad)
			if !errors.Is(err, spec.ErrNotStepped) || !strings.Contains(err.Error(), "put back as it was") || !strings.Contains(err.Error(), "step "+strconv.Itoa(len(bad))) {
				t.Fatalf("the open says %v, want the step that failed and that the database was put back", err)
			}
			db, hot, err := openThrough(t, p, all[:olderAt])
			if err != nil {
				t.Fatalf("the older skein does not open it: %v", err)
			}
			if err := closeBounded(p, hot.within(), db); err != nil {
				t.Fatal(err)
			}
			if n := numberAt(t, p, o.count); n != 1 {
				t.Errorf("it holds %d of the older skein's row, want 1", n)
			}
		})
	}
}

// What it costs when this fails: a full disk, or a folder skein can't write,
// has an update change the database with nothing to go back to.
func TestNoStepIsMadeWithoutACopy(t *testing.T) {
	t.Parallel()
	o := openers()[0]
	p, all := older(t, o, paths.Dirs{State: isolate.TempDir(t)})
	inTheWay := filepath.Join(p+beforeStep+"3", "a")
	if err := os.MkdirAll(inTheWay, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openThrough(t, p, all); !errors.Is(err, spec.ErrNotStepped) || !strings.Contains(err.Error(), "could not be copied") {
		t.Fatalf("the open says %v, want that it could not be copied", err)
	}
	if v := numberAt(t, p, "SELECT max(version) FROM "+migrate.Table); v != 3 {
		t.Errorf("the database is at version %d, want 3 still", v)
	}
}

// What it costs when this fails: every update leaves a whole copy of every
// database, and the disk fills.
func TestTheNewestTwoCopiesAreKept(t *testing.T) {
	t.Parallel()
	p := filepath.Join(isolate.TempDir(t), "fleet.duckdb")
	for _, v := range []string{"2", "9", "10", "10.part", "x"} {
		if err := os.WriteFile(p+beforeStep+v, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := dropBefore(p, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + beforeStep + "2"); !os.IsNotExist(err) {
		t.Errorf("the oldest copy: %v, want %v", err, fs.ErrNotExist)
	}
	if got := copiesOf(t, p); !slices.Equal(got, []string{"10", "10.part", "9", "x"}) {
		t.Errorf("what is left is %v, want the copies of 9 and 10 and what is no copy", got)
	}
}

// A database below the copies already beside it, as one put back from an older
// backup is, keeps the copy its own step is undone from.
//
// What it costs when this fails: the step runs with no copy, and one that
// fails leaves a person's history half changed with nothing to put back.
func TestTheCopyJustMadeStaysBesideHigherOnes(t *testing.T) {
	t.Parallel()
	for _, o := range openers() {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			p, all := older(t, o, paths.Dirs{State: isolate.TempDir(t)})
			for _, v := range []string{"5", "7"} {
				if err := os.WriteFile(p+beforeStep+v, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			bad := append(slices.Clone(all), migrate.Step{Version: len(all) + 1, Statements: []string{"ALTER TABLE no_such_table ADD COLUMN a BIGINT"}})
			if _, _, err := openThrough(t, p, bad); err == nil || !strings.Contains(err.Error(), "put back as it was") {
				t.Fatalf("the open says %v, want that the database was put back", err)
			}
			if n := numberAt(t, p, o.count); n != 1 {
				t.Errorf("it holds %d of the older skein's row, want 1", n)
			}
			db, hot, err := openThrough(t, p, all)
			if err != nil {
				t.Fatal(err)
			}
			if err := closeBounded(p, hot.within(), db); err != nil {
				t.Fatal(err)
			}
			if got := copiesOf(t, p); !slices.Equal(got, []string{"3", "7"}) {
				t.Errorf("the copies are of %v, want the one just made, 3, and the newest other, 7", got)
			}
		})
	}
}
