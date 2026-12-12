//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/birdtable/go-sql/migrate"
	gowrite "github.com/birdtable/go-sql/write"

	"github.com/birdtable/skein/schema/ddl"
)

// ErrNewer is a database a newer skein wrote: its version is past this
// program's last step, so it is refused on open and none of it is read (R5).
var ErrNewer = migrate.ErrNewer

// stepsBuilt is empty in every build skein ships. A test that plays a newer
// skein links one of its programs with
// -X github.com/birdtable/skein/internal/engine/store.stepsBuilt=<n>, and its
// databases step to version n, each step past the record's making nothing:
// what a newer skein's database is to this one, a version past its last.
var stepsBuilt string //nolint:gochecknoglobals // set only at link time, by a test's build

// laterTables are the live tables a step after the first makes, each by the
// version of its step: a table the record gained after v0.4.0, kept out of
// step 1 so that step stays as v0.4.0 made it.
var laterTables = map[string]int{"probe_runs": 2} //nolint:gochecknoglobals // the record's data, read only

// madeAtStep is the version of the step that makes the live table name: 1,
// unless laterTables says another.
func madeAtStep(name string) int {
	if v, ok := laterTables[name]; ok {
		return v
	}
	return 1
}

// steps are the record's versions in a database of sc, one migrate step a
// version. Step 1 is the record as v0.4.0 made it, the door's number 16:
// each of its tables is made only where it is missing, so a database v0.4.0
// made, which holds them and no version, steps to 1 and keeps every row. A
// change to a table after it is a step of its own, never a change to step 1
// (TestStepOneIsTheRecordAsVersionZeroFourMadeIt). Step 2 makes the tables
// laterTables names for 2, in a fleet's database; the machine's has none to
// make, and steps to 2 with it so the two scopes' versions move together.
func steps(sc scope) ([]migrate.Step, error) {
	live, err := liveTables(sc, 1)
	if err != nil {
		return nil, err
	}
	first := live
	if sc == fleetScope {
		facts, err := schema()
		if err != nil {
			return nil, err
		}
		sources, err := sourcesTable()
		if err != nil {
			return nil, err
		}
		first = append(append(facts, live...), sources)
	}
	later, err := liveTables(sc, 2)
	if err != nil {
		return nil, err
	}
	out := []migrate.Step{{Version: 1, Statements: first}, {Version: 2, Statements: later}}
	built, _ := strconv.Atoi(stepsBuilt) //nolint:errcheck // a build that links none, or no number, has the record's steps alone
	for v := len(out) + 1; v <= built; v++ {
		out = append(out, migrate.Step{Version: v})
	}
	return out, nil
}

// stepUp makes the steps of sc that db has not had, through a writer of
// go-sql's on db, closed again before the store's own Writer starts: one
// writer at a time. A database newer than the program is refused, naming
// both versions.
func stepUp(ctx context.Context, db *sql.DB, sc scope) error {
	all, err := steps(sc)
	if err != nil {
		return err
	}
	w := gowrite.New(db, gowrite.Options{})
	err = migrate.Run(ctx, w, ddl.DuckDB, all)
	if errors.Is(err, ErrNewer) {
		err = fmt.Errorf("a newer skein wrote it, so this one reads none of it: %w", err)
	}
	return errors.Join(err, w.Close())
}
