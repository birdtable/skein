//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-sql/migrate"
	gowrite "github.com/birdtable/go-sql/write"

	"github.com/birdtable/skein/schema/ddl"
)

// ErrNewer is a database a newer skein wrote: its version is past this
// program's last step, so it is refused on open and none of it is read (R5).
var ErrNewer = migrate.ErrNewer

// stepsBuilt is empty in every build skein ships. A test that plays a newer
// skein links one of its programs with
// -X github.com/birdtable/skein/internal/database/store.stepsBuilt=<n>, and its
// databases step to version n, each step past the record's making nothing:
// what a newer skein's database is to this one, a version past its last.
var stepsBuilt string //nolint:gochecknoglobals // set only at link time, by a test's build

// jobRunsName is the table step 1 makes.
const jobRunsName = "job_runs"

// jobRunsV1 is job_runs as step 1 makes it: the table as v0.4.0 made it, with the load and pressure at
// each end and none of what a run used (step 2). Frozen: a database v0.4.0 made holds this table, and
// step 2 gives it the rest. The record's schema defines job_runs and is its one writer, so the table's
// name joins the statement here and no scan of the store's code reads this history as a second
// definition (internal/tooling/repo's one-writer test).
const jobRunsV1 = "CREATE TABLE IF NOT EXISTS " + jobRunsName + ` (
  machine VARCHAR NOT NULL,
  job VARCHAR NOT NULL,
  slot BIGINT NOT NULL CHECK (slot >= 0),
  started_at TIMESTAMPTZ NOT NULL,
  queued_at TIMESTAMPTZ NOT NULL CHECK (queued_at <= started_at),
  ended_at TIMESTAMPTZ CHECK (ended_at >= started_at),
  exit BIGINT,
  project VARCHAR,
  agent VARCHAR,
  kind VARCHAR,
  priority BIGINT NOT NULL,
  command VARCHAR NOT NULL,
  load_start DOUBLE CHECK (load_start >= 0),
  load_end DOUBLE CHECK (load_end >= 0),
  pressure_start VARCHAR,
  pressure_end VARCHAR,
  PRIMARY KEY (machine, job, slot, started_at)
);`

// jobRunsStep2 gives job_runs what a run used and the load it ran under, each
// column made only where it is missing. DuckDB adds a column with no CHECK and no NOT NULL, so the
// columns are plain here, in a fresh database as in a stepped one (both run step 1, then this), and
// the bounds the record names are held by spec.JobRun's Check on the way in; load_suspect reads NULL
// as false, the row of a run that ended before step 2.
var jobRunsStep2 = []string{ //nolint:gochecknoglobals // the step's statements, read only
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS cpu_s DOUBLE",
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS rss_peak BIGINT",
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS load_max DOUBLE",
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS load_mean DOUBLE",
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS load_suspect BOOLEAN DEFAULT false",
}

// jobRunsStep3 gives job_runs the tree a run ran on and the tier it proves of
// it ([jobs.<name>.proves]), each made only where it is missing.
var jobRunsStep3 = []string{ //nolint:gochecknoglobals // the step's statements, read only
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS tree VARCHAR",
	"ALTER TABLE job_runs ADD COLUMN IF NOT EXISTS proves VARCHAR",
}

// engineRunsName is a table step 1 makes, and engineRunsV1 that table as it makes it: frozen, as
// jobRunsV1 is, its name joined here for the same reason.
const (
	engineRunsName = "engine_runs"
	engineRunsV1   = "CREATE TABLE IF NOT EXISTS " + engineRunsName + ` (
  machine VARCHAR NOT NULL,
  started_at TIMESTAMPTZ NOT NULL,
  started_by VARCHAR NOT NULL CHECK (started_by IN ('service', 'hand')),
  last_seen_at TIMESTAMPTZ NOT NULL,
  stopped_at TIMESTAMPTZ,
  stop_reason VARCHAR CHECK (stop_reason IN ('signal', 'command', 'replaced', 'failed')),
  PRIMARY KEY (machine, started_at)
);`
)

// engineRunsStep4 gives engine_runs whether a run stopped by itself. A column of its own, since DuckDB
// widens no CHECK in place and stop_reason's holds four words.
var engineRunsStep4 = []string{ //nolint:gochecknoglobals // the step's statements, read only
	"ALTER TABLE engine_runs ADD COLUMN IF NOT EXISTS rested BOOLEAN DEFAULT false",
}

// machineRoomName is a table step 1 makes, and machineRoomV1 that table as it makes it: frozen, as
// jobRunsV1 is, its name joined here for the same reason.
const (
	machineRoomName = "machine_room"
	machineRoomV1   = "CREATE TABLE IF NOT EXISTS " + machineRoomName + ` (
  machine VARCHAR NOT NULL,
  resource VARCHAR NOT NULL CHECK (resource IN ('memory', 'job_slot', 'login')),
  holder VARCHAR NOT NULL,
  project VARCHAR,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  since TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (machine, resource, holder)
);`
)

// machineRoomStep6 gives machine_room what a job slot's row says more, each column made only where it
// is missing. spec.RoomHolding's Check holds what the record can't: a job slot's row names its queue.
var machineRoomStep6 = []string{ //nolint:gochecknoglobals // the step's statements, read only
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS queue VARCHAR",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS slot BIGINT",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS job VARCHAR",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS agent VARCHAR",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS kind VARCHAR",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS priority BIGINT",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS pid BIGINT",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS command VARCHAR",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS read_since TIMESTAMPTZ",
	"ALTER TABLE machine_room ADD COLUMN IF NOT EXISTS unread VARCHAR",
}

// agentShownStep5 gives agent_shown what the launcher said of the agent's pane, each column made only
// where it is missing: step 4 makes the table as the record has it now, whole in a fresh database and
// without them in one an older skein stepped. spec.AgentShown's Check holds the pane's words.
var agentShownStep5 = []string{ //nolint:gochecknoglobals // the step's statements, read only
	"ALTER TABLE agent_shown ADD COLUMN IF NOT EXISTS pane VARCHAR",
	"ALTER TABLE agent_shown ADD COLUMN IF NOT EXISTS pane_exit BIGINT",
	"ALTER TABLE agent_shown ADD COLUMN IF NOT EXISTS pane_why VARCHAR",
	"ALTER TABLE agent_shown ADD COLUMN IF NOT EXISTS pane_started TIMESTAMPTZ",
	"ALTER TABLE agent_shown ADD COLUMN IF NOT EXISTS pane_at TIMESTAMPTZ",
}

// laterTables are the live tables a step after the first makes, each by the
// version of its step: a table the record gained after v0.4.0, kept out of
// step 1 so that step stays as v0.4.0 made it.
var laterTables = map[string]int{"probe_runs": 2, "app_looks": 3, agentShownTable: 4, upkeepSettingsTable: 5, accountWindowsName: 7} //nolint:gochecknoglobals // the record's data, read only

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
// (TestStepOneIsTheRecordAsVersionZeroFourMadeIt).
func steps(sc scope) ([]migrate.Step, error) {
	live, err := liveTables(sc, 1)
	if err != nil {
		return nil, err
	}
	first := slices.Clone(live)
	if sc == machineScope {
		// step 1's tables are as v0.4.0 made them: the record's have the columns of the steps since
		for name, v1 := range map[string]string{jobRunsName: jobRunsV1, engineRunsName: engineRunsV1, machineRoomName: machineRoomV1} {
			i := slices.IndexFunc(first, func(q string) bool { return strings.HasPrefix(q, "CREATE TABLE IF NOT EXISTS "+name+" (") })
			if i < 0 {
				return nil, errors.New("the record's machine tables hold no " + name)
			}
			first[i] = v1
		}
	}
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
	out := []migrate.Step{{Version: 1, Statements: first}}
	made, last := 2, 4 // the steps that make tables
	if sc == machineScope {
		out = append(out, migrate.Step{Version: 2, Statements: jobRunsStep2}, migrate.Step{Version: 3, Statements: jobRunsStep3},
			migrate.Step{Version: 4, Statements: engineRunsStep4})
		made, last = 5, 5
	}
	for v := made; v <= last; v++ {
		later, err := liveTables(sc, v)
		if err != nil {
			return nil, err
		}
		out = append(out, migrate.Step{Version: v, Statements: later})
	}
	if sc == fleetScope {
		out = append(out, migrate.Step{Version: 5, Statements: agentShownStep5})
	} else {
		accounts, err := liveTables(sc, 7)
		if err != nil {
			return nil, err
		}
		out = append(out, migrate.Step{Version: 6, Statements: machineRoomStep6}, migrate.Step{Version: 7, Statements: accounts})
	}
	built, _ := strconv.Atoi(stepsBuilt) //nolint:errcheck // a build that links none, or no number, has the record's steps alone
	for v := out[len(out)-1].Version + 1; v <= built; v++ {
		out = append(out, migrate.Step{Version: v})
	}
	return out, nil
}

// stepUp makes the steps of sc that db has not had (stepThrough).
func stepUp(ctx context.Context, db *sql.DB, sc scope) error {
	all, err := steps(sc)
	if err != nil {
		return err
	}
	return stepThrough(ctx, db, all)
}

// stepThrough makes those of all that db has not had, through a writer of
// go-sql's on db, closed again before the store's own Writer starts: one
// writer at a time. A database newer than the program is refused, naming
// both versions.
func stepThrough(ctx context.Context, db *sql.DB, all []migrate.Step) error {
	w := gowrite.New(db, gowrite.Options{})
	err := migrate.Run(ctx, w, ddl.DuckDB, all)
	if errors.Is(err, ErrNewer) {
		err = fmt.Errorf("a newer skein wrote it, so this one reads none of it: %w", err)
	}
	return errors.Join(err, w.Close())
}
