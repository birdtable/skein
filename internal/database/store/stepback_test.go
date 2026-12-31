//go:build cgo

package store

import (
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-sql/migrate"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// layoutOf is the version release leaves a database of sc at.
func layoutOf(t *testing.T, release string, sc scope) int {
	t.Helper()
	l, err := spec.DatabaseLayoutOf(release)
	if err != nil {
		t.Fatal(err)
	}
	if sc == machineScope {
		return l.Machine
	}
	return l.Fleet
}

// A database goes forward to this release, back to the older one and forward
// again. The older one opens it and reads and writes its own tables, beside
// what this release added to them, and every row either wrote is there at the
// end. The statements are the older release's own, as it shipped them.
//
// What it costs when this fails: a person who goes back has an Engine that
// refuses its databases, or one that writes over what the newer one kept, and
// a person who then updates again has databases that can't be stepped.
func TestADatabaseGoesBackAndForwardWithEveryRow(t *testing.T) {
	t.Parallel()
	// by scope: what this release writes, what the older one then writes over it, and what is read at the end
	newer := map[scope][]string{
		machineScope: {
			`INSERT INTO machine_room (machine, resource, holder, project, amount, since, queue, pid) VALUES ('box', 'memory', 'acme/hub', 'acme', 1, now(), 'check', 7)`,
			`INSERT INTO upkeep_settings (database, keep_days, keep_from, sweep_every_ms, edge_ok_days, edge_failed_days, max_bytes, set_at) VALUES ('machine', 90, 'default', 1, 1, 1, 1, now())`,
		},
		fleetScope: {
			`INSERT INTO agent_shown (project, agent, state, pane) VALUES ('acme', 'hub', 'idle', 'up')`,
		},
	}
	between := map[scope][]string{
		machineScope: {
			`INSERT INTO machine_room (machine, resource, holder, project, amount, since) VALUES ('box', 'memory', 'acme/hub', 'acme', 2, now())
			ON CONFLICT (machine, resource, holder) DO UPDATE SET project = excluded.project, amount = excluded.amount
			WHERE machine_room.project IS DISTINCT FROM excluded.project OR machine_room.amount <> excluded.amount`,
			`INSERT INTO machine_room (machine, resource, holder, project, amount, since) VALUES ('box', 'login', 'tidy/hub', 'tidy', 1, now())`,
			`INSERT INTO machine_room (machine, resource, holder, project, amount, since) VALUES ('box', 'login', 'gone', 'tidy', 1, now())`,
			`DELETE FROM machine_room WHERE machine = 'box' AND resource = 'login' AND holder = 'gone'`,
		},
		fleetScope: {
			`INSERT INTO cursors (source, cursor) VALUES ('back', '8')`,
		},
	}
	kept := map[scope][]string{
		machineScope: {
			`SELECT count(*) FROM machine_room WHERE holder = 'acme/hub' AND amount = 2 AND queue = 'check' AND pid = 7`,
			`SELECT count(*) FROM machine_room WHERE holder = 'tidy/hub' AND queue IS NULL`,
			`SELECT count(*) + 1 FROM machine_room WHERE holder = 'gone'`,
			`SELECT count(*) FROM upkeep_settings WHERE keep_days = 90`,
		},
		fleetScope: {
			`SELECT count(*) FROM agent_shown WHERE agent = 'hub' AND pane = 'up'`,
			`SELECT count(*) FROM cursors WHERE source = 'back'`,
		},
	}
	version := "SELECT max(version) FROM " + migrate.Table
	for _, release := range spec.DatabaseReleases() {
		for _, o := range openers() {
			t.Run(release+" "+o.name, func(t *testing.T) {
				t.Parallel()
				d := paths.Dirs{State: isolate.TempDir(t)}
				p, all := older(t, o, d)
				at := layoutOf(t, release, o.sc)
				forward := func(then func(spec.StepsBack) error) {
					t.Helper()
					db, err := o.open(t.Context(), d)
					if err != nil {
						t.Fatal(err)
					}
					b, ok := db.(spec.StepsBack)
					if !ok {
						t.Fatalf("%T is not set back", db)
					}
					if err := then(b); err != nil {
						t.Error(err)
					}
					if err := db.Close(); err != nil {
						t.Fatal(err)
					}
				}
				forward(func(spec.StepsBack) error { return nil })
				raw(t, p, newer[o.sc]...)
				for range 2 { // a second time finds nothing to do, as after a stop that failed half way
					forward(func(b spec.StepsBack) error { return b.StepBack(t.Context(), at) })
					if v := numberAt(t, p, version); v != at {
						t.Fatalf("set back, it is at version %d, want %s's %d", v, release, at)
					}
				}
				db, hot, err := openThrough(t, p, all[:at])
				if err != nil {
					t.Fatalf("%s does not open it: %v", release, err)
				}
				if err := closeBounded(p, hot.within(), db); err != nil {
					t.Fatal(err)
				}
				raw(t, p, between[o.sc]...)
				forward(func(spec.StepsBack) error { return nil })
				if v := numberAt(t, p, version); v != len(all) {
					t.Errorf("forward again, it is at version %d, want %d", v, len(all))
				}
				for _, q := range append([]string{o.count}, kept[o.sc]...) {
					if n := numberAt(t, p, q); n != 1 {
						t.Errorf("%s: %d, want 1", q, n)
					}
				}
			})
		}
	}
}

// adds are the statements an older release's tables can take and still be
// read and written by it: a table it has not, or a column it need not name.
var adds = regexp.MustCompile(`^(CREATE TABLE IF NOT EXISTS \w+ \(|ALTER TABLE \w+ ADD COLUMN IF NOT EXISTS \w+ \w+( DEFAULT \w+)?$)`)

// Every step past a release a person can go back to only adds, and can be
// made a second time.
//
// What it costs when this fails: a step that renames, drops or tightens
// something ships, and the way back leaves the older release's Engine with
// tables it can't write.
func TestAStepPastAReleaseToGoBackToOnlyAdds(t *testing.T) {
	t.Parallel()
	for _, release := range spec.DatabaseReleases() {
		for _, sc := range []scope{fleetScope, machineScope} {
			all, err := steps(sc)
			if err != nil {
				t.Fatal(err)
			}
			at := layoutOf(t, release, sc)
			if at < 1 || at > len(all) {
				t.Fatalf("%s's layout is %d, and there are %d steps", release, at, len(all))
			}
			for _, s := range all[at:] {
				for _, q := range s.Statements {
					if !adds.MatchString(strings.TrimSpace(q)) {
						t.Errorf("step %d, after %s: %.90q does more than add", s.Version, release, q)
					}
				}
			}
		}
	}
	for _, q := range []string{"ALTER TABLE a DROP COLUMN b", "ALTER TABLE a ADD COLUMN b VARCHAR", "ALTER TABLE a ADD COLUMN IF NOT EXISTS b VARCHAR NOT NULL", "CREATE TABLE a (b VARCHAR)"} {
		if adds.MatchString(q) {
			t.Errorf("%q reads as one that only adds: the test cannot tell", q)
		}
	}
}
