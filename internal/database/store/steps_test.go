//go:build cgo

package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// opener is how a database of a scope is opened, as the Engine opens it,
// where it lies, and a row of one of its tables with the count that finds it.
type opener struct {
	name       string
	sc         scope
	open       func(context.Context, paths.Dirs) (io.Closer, error)
	path       func(paths.Dirs) (string, error)
	row, count string
}

// openers are the fleet's and the machine's.
func openers() []opener {
	return []opener{
		{"a fleet's", fleetScope,
			func(ctx context.Context, d paths.Dirs) (io.Closer, error) { return OpenFleetWriter(ctx, d, "acme") },
			func(d paths.Dirs) (string, error) { return d.FleetDatabase("acme") },
			`INSERT INTO cursors (source, cursor) VALUES ('box', '7')`,
			`SELECT count(*) FROM cursors WHERE source = 'box' AND cursor = '7'`},
		{"the machine's", machineScope,
			func(ctx context.Context, d paths.Dirs) (io.Closer, error) { return OpenMachineWriter(ctx, d) },
			paths.Dirs.MachineDatabase,
			`INSERT INTO engine_runs (machine, started_at, started_by, last_seen_at) VALUES ('box', now(), 'hand', now())`,
			`SELECT count(*) FROM engine_runs WHERE machine = 'box' AND started_by = 'hand'`},
	}
}

// raw runs statements on the database at path, outside the store's openers,
// as another program of skein's left it.
func raw(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := connect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, q := range statements {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
	}
}

// numberAt is the one number query reads from the database at path.
func numberAt(t *testing.T, path, query string) int {
	t.Helper()
	db, err := connect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// A database v0.4.0 made holds the record's tables and no version: opened, it
// steps to version 1 and keeps its rows, and opened again it stays there.
//
// What it costs when this fails: the first open after the upgrade loses the
// fleet's record or remakes it, or a database is never given a version and
// the next step is made over it again.
func TestADatabaseVersionZeroFourMadeStepsToOneAndKeepsItsRows(t *testing.T) {
	t.Parallel()
	for _, o := range openers() {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			d := paths.Dirs{State: isolate.TempDir(t)}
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
			raw(t, p, append(all[0].Statements, o.row)...)
			for range 2 {
				db, err := o.open(t.Context(), d)
				if err != nil {
					t.Fatalf("open %s database v0.4.0 made: %v", o.name, err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if v := numberAt(t, p, "SELECT max(version) FROM "+migrate.Table); v != len(all) {
				t.Errorf("%s database v0.4.0 made is at version %d after two opens, want its last step, %d", o.name, v, len(all))
			}
			if n := numberAt(t, p, o.count); n != 1 {
				t.Errorf("%s database kept %d of the row v0.4.0 wrote, want 1", o.name, n)
			}
		})
	}
}

// A database at a version past this program's last step, one a newer skein
// wrote, is refused as it is opened, with ErrNewer and both versions named,
// and nothing of it is read.
//
// What it costs when this fails: a skein agent run after a newer one reads tables
// whose shape it does not know, and status and the view show what it read
// wrong as so (R5: unread, never a default).
func TestADatabaseANewerSkeinWroteIsRefusedOnOpen(t *testing.T) {
	t.Parallel()
	for _, o := range openers() {
		t.Run(o.name, func(t *testing.T) {
			t.Parallel()
			d := paths.Dirs{State: isolate.TempDir(t)}
			p, err := o.path(d)
			if err != nil {
				t.Fatal(err)
			}
			all, err := steps(o.sc)
			if err != nil {
				t.Fatal(err)
			}
			newer := len(all) + 1
			db, err := o.open(t.Context(), d)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			raw(t, p, "CREATE TABLE IF NOT EXISTS "+migrate.Table+" (version INTEGER PRIMARY KEY)",
				"INSERT INTO "+migrate.Table+" (version) VALUES ("+strconv.Itoa(newer)+")")
			db, err = o.open(t.Context(), d)
			if err == nil {
				_ = db.Close()
				t.Fatalf("%s database at version %d opened, want it refused as a newer skein's", o.name, newer)
			}
			said := err.Error()
			if !errors.Is(err, ErrNewer) || !strings.Contains(said, "a newer skein wrote it") ||
				!strings.Contains(said, "version "+strconv.Itoa(newer)) || !strings.Contains(said, "last step is "+strconv.Itoa(len(all))) || !strings.Contains(said, p) {
				t.Errorf("%s database at version %d: %v, want ErrNewer naming it, its version and the last step, %d", o.name, newer, err, len(all))
			}
		})
	}
}

// Step 1 is the record as v0.4.0 made it, and never changes: a change to a
// table is a step of its own. The digests are of each scope's step 1, one
// statement a line.
//
// What it costs when this fails: a table changed in step 1 is made in a new
// database and never in one at version 1 already, so two machines' databases
// of one version hold two shapes.
func TestStepOneIsTheRecordAsVersionZeroFourMadeIt(t *testing.T) {
	t.Parallel()
	for sc, want := range map[scope]string{
		fleetScope:   "9e702d2a49b6983951c50457e6c8e136ee0a75ab85cf2e80741dab28b7e8cc31",
		machineScope: "d743caefa1521c48fbf2dde47fcda306869c011afd7877733601eae0cd897b34",
	} {
		all, err := steps(sc)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(strings.Join(all[0].Statements, "\n")))
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("step 1 of the %v scope has the digest %s, want %s: a change to a table after v0.4.0 is a step of its own (steps), and step 1 stays as it was", map[scope]string{fleetScope: "fleet", machineScope: "machine"}[sc], got, want)
		}
	}
}

// Every build skein ships has the record's steps alone: only a test's build
// links stepsBuilt.
//
// What it costs when this fails: a release writes a version past its own
// record, and the release after it refuses its databases as a newer skein's.
func TestThisBuildHasTheRecordsStepsAlone(t *testing.T) {
	t.Parallel()
	for _, sc := range []scope{fleetScope, machineScope} {
		all, err := steps(sc)
		if err != nil {
			t.Fatal(err)
		}
		want := map[scope]int{fleetScope: 5, machineScope: 4}[sc]
		if stepsBuilt != "" || len(all) != want {
			t.Errorf("this build linked stepsBuilt %q and has %d steps, want none linked and %d", stepsBuilt, len(all), want)
		}
	}
}

// A fleet's database stepped by a skein before the pane was stored gets the
// pane's columns, keeps its rows, and holds a pane told after.
//
// What it costs when this fails: a fleet made before this release sends no
// row again, since the columns are only in a database made new.
func TestADatabaseWithNoPaneGetsItsColumns(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	f := openShown(t, dirs)
	f.show(t, spec.AgentShown{Agent: "hub", Need: &spec.ShownNeed{Need: "permission"}})
	if err := f.w.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	older := []string{"DELETE FROM " + migrate.Table + " WHERE version >= 5"}
	for _, c := range []string{"pane", "pane_exit", "pane_why", "pane_started", "pane_at"} {
		older = append(older, "ALTER TABLE "+agentShownTable+" DROP COLUMN "+c)
	}
	raw(t, p, older...)

	again := openShown(t, dirs)
	if hub := shownOf(t, again.w)["hub"]; hub.Need == nil || hub.Need.Need != "permission" || hub.Pane != nil {
		t.Errorf("after the step hub is shown as %+v, want what it had and no pane", hub)
	}
	again.show(t, wholeShown("hub", at0(t)))
	if hub := shownOf(t, again.w)["hub"]; hub.Pane == nil || hub.Pane.Pane != spec.PaneGone || hub.Pane.Exit == nil {
		t.Errorf("a pane told after the step is held as %+v", hub.Pane)
	}
}
