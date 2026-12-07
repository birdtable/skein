//go:build cgo

package store

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// referencesFile is schema/ddl's references.sql, from this package's folder:
// one orphan-count query per relation, each after its name as a comment.
const referencesFile = "../../../schema/ddl/testdata/references.sql"

// recordDB is a scratch database holding every table of the record as
// schema/ddl renders it for DuckDB, opened as the store opens its own:
// extensions neither downloaded nor loaded.
func recordDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := connect(t.Context(), isolate.TempDir(t)+"/record.duckdb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	src, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), src); err != nil {
		t.Fatalf("DuckDB refuses the record's DDL: %v", err)
	}
	return db
}

// Every table of the record, of every kind, is made in DuckDB from the DDL
// schema/ddl renders for it, with extensions off as the store opens a
// database.
//
// What it costs when this fails: the record's DuckDB DDL is checked only as
// text, and the first database the Engine makes from it fails as it opens.
func TestDuckDBMakesEveryTableOfTheRecord(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	var autoload bool
	if err := db.QueryRowContext(t.Context(), "SELECT current_setting('autoload_known_extensions')").Scan(&autoload); err != nil || autoload {
		t.Errorf("the scratch database has autoload %v (%v), want it off as the store's", autoload, err)
	}
	var want []string
	for _, tb := range record.Tables() {
		want = append(want, tb.Name)
	}
	slices.Sort(want)
	rows, err := db.QueryContext(t.Context(), "SELECT table_name FROM information_schema.tables WHERE table_schema = 'main' ORDER BY table_name")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		got = append(got, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("DuckDB holds the tables %v, the record's are %v", got, want)
	}
}

// A reference is one query of references.sql and its relation's name.
type reference struct{ name, query string }

// references are references.sql's queries, by its comment lines.
func references(t *testing.T) []reference {
	t.Helper()
	b, err := os.ReadFile(referencesFile)
	if err != nil {
		t.Fatal(err)
	}
	var out []reference
	sc := bufio.NewScanner(bytes.NewReader(b))
	name := ""
	for sc.Scan() {
		line := sc.Text()
		if n, ok := strings.CutPrefix(line, "-- "); ok {
			name = n
			continue
		}
		if name == "" || line == "" {
			t.Fatalf("references.sql has a query with no name: %q", line)
		}
		out = append(out, reference{name, line})
		name = ""
	}
	if len(out) == 0 {
		t.Fatal("references.sql holds no query")
	}
	return out
}

// orphans are the queries of refs that count a row, by name, with the count.
func orphans(t *testing.T, db *sql.DB, refs []reference) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, r := range refs {
		var n int
		if err := db.QueryRowContext(t.Context(), r.query).Scan(&n); err != nil {
			t.Fatalf("DuckDB refuses the query of %s: %v", r.name, err)
		}
		if n != 0 {
			out[r.name] = n
		}
	}
	return out
}

// The three relations an orphan is put under.
const (
	partsToVersions = "config_parts(config_version_id) -> config_versions(id)"
	runsToVersions  = "runs(config_version_id) -> config_versions(id)"
	stateToMachines = "agent_state(machine) -> machines(machine)"
)

// Every query of references.sql runs in DuckDB and counts no orphan in an
// empty record, nor once a parent and its children are put for three
// relations (config_parts and runs under config_versions, agent_state under
// machines). A child whose parent is not there is counted, 1, by its own
// relation's query and by no other.
//
// What it costs when this fails: DuckDB holds no key, so these queries are
// all that checks the record's relations, and a row whose parent is gone
// goes unseen.
func TestDuckDBCountsTheRecordsOrphans(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	refs := references(t)
	if got := orphans(t, db, refs); len(got) != 0 {
		t.Errorf("an empty record counts orphans: %v", got)
	}
	names := make([]string, len(refs))
	for i, r := range refs {
		names[i] = r.name
	}
	for _, n := range []string{partsToVersions, runsToVersions, stateToMachines} {
		if !slices.Contains(names, n) {
			t.Fatalf("references.sql has no query for %s", n)
		}
	}

	exec(t, db,
		`INSERT INTO machines (machine, first_seen_at, last_seen_at) VALUES ('box', now(), now())`,
		`INSERT INTO config_versions (id, first_seen_at, last_seen_at) VALUES ('cv-1', now(), now())`,
		`INSERT INTO config_parts (config_version_id, part_kind, name) VALUES ('cv-1', 'skill', 'pickup')`,
		`INSERT INTO runs (id, project, agent, machine, config_version_id, started_at) VALUES ('run-1', 'acme', 'hub', 'box', 'cv-1', now())`,
		`INSERT INTO agent_state (project, agent, machine, state, launcher, since, seen_at) VALUES ('acme', 'hub', 'box', 'running', 'tmux', now(), now())`)
	if got := orphans(t, db, refs); len(got) != 0 {
		t.Errorf("a record whose children all have their parents counts orphans: %v", got)
	}

	for _, c := range []struct{ relation, orphan, undo string }{
		{partsToVersions,
			`INSERT INTO config_parts (config_version_id, part_kind, name) VALUES ('cv-gone', 'skill', 'pickup')`,
			`DELETE FROM config_parts WHERE config_version_id = 'cv-gone'`},
		{runsToVersions,
			`INSERT INTO runs (id, project, agent, machine, config_version_id, started_at) VALUES ('run-2', 'acme', 'hub', 'box', 'cv-gone', now())`,
			`DELETE FROM runs WHERE id = 'run-2'`},
		{stateToMachines,
			`INSERT INTO agent_state (project, agent, machine, state, launcher, since, seen_at) VALUES ('acme', 'builder-2', 'gone', 'running', 'tmux', now(), now())`,
			`DELETE FROM agent_state WHERE machine = 'gone'`},
	} {
		exec(t, db, c.orphan)
		if got := orphans(t, db, refs); len(got) != 1 || got[c.relation] != 1 {
			t.Errorf("with one orphan under %s the counts are %v, want it alone at 1", c.relation, got)
		}
		exec(t, db, c.undo)
	}
}

// exec runs each statement in db.
func exec(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// A value of each type the record added for DuckDB, put into a column of
// that type, is read back as it was put: a time (to the millisecond, in
// another zone), a bool, a decimal (exact, not a float), a text list, a
// duration, a JSON document and a blob holding every byte value.
//
// What it costs when this fails: a type maps to a DuckDB type that keeps
// less than the record says, and a price, a timer or a hash comes back
// changed.
func TestDuckDBKeepsAValueOfEachRecordType(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	at := time.Date(2026, 12, 7, 7, 30, 0, 123_000_000, time.FixedZone("CET", 3600))
	blob := make([]byte, 256)
	for i := range blob {
		blob[i] = byte(i)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO work_items (pattern, external_id, source_id, scope, acceptance_ids, read_at, disputed)
		VALUES ('gh', '42', 1, ?, ['a-1', 'a-2'], ?, true)`, `{"files":["a.go"],"n":2}`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO prices (model, from_day, per_mtok_in, per_search) VALUES ('opus', '2026-12-07', ?, ?)`,
		"0.000003125", "10.000000001"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO timers (project, name, every, fires_at, action) VALUES ('acme', 'report', INTERVAL 90 MINUTE, ?, 'report')`, at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO checkpoints (source_id, format, state, state_sum) VALUES (1, 1, ?, ?)`, blob, []byte{}); err != nil {
		t.Fatal(err)
	}

	var (
		readAt   time.Time
		disputed bool
		ids      duckdb.Composite[[]string]
		scope    string
		in, srch string
		every    duckdb.Interval
		state    []byte
	)
	for _, r := range []struct {
		q    string
		dest []any
	}{
		{`SELECT read_at, disputed, acceptance_ids, scope::VARCHAR FROM work_items`, []any{&readAt, &disputed, &ids, &scope}},
		{`SELECT per_mtok_in::VARCHAR, per_search::VARCHAR FROM prices`, []any{&in, &srch}},
		{`SELECT every FROM timers`, []any{&every}},
		{`SELECT state FROM checkpoints`, []any{&state}},
	} {
		if err := db.QueryRowContext(t.Context(), r.q).Scan(r.dest...); err != nil {
			t.Fatalf("%s: %v", r.q, err)
		}
	}
	if !readAt.Equal(at) {
		t.Errorf("time: read %v, put %v", readAt, at)
	}
	if !disputed {
		t.Error("bool: read false, put true")
	}
	if got := ids.Get(); !slices.Equal(got, []string{"a-1", "a-2"}) {
		t.Errorf("text[]: read %v, put [a-1 a-2]", got)
	}
	if scope != `{"files":["a.go"],"n":2}` {
		t.Errorf("json: read %s", scope)
	}
	if in != "0.000003125" || srch != "10.000000001" {
		t.Errorf("decimal: read %s and %s, put 0.000003125 and 10.000000001", in, srch)
	}
	if every != (duckdb.Interval{Micros: (90 * time.Minute).Microseconds()}) {
		t.Errorf("duration: read %+v, put 90 minutes", every)
	}
	if !bytes.Equal(state, blob) {
		t.Errorf("blob: read %d bytes, put the 256 byte values in order", len(state))
	}
}

// content keeps a payload once, found by its sha256: a second put of the
// same digest with ON CONFLICT DO NOTHING leaves the one row, and the bytes
// read back hash to the digest. A digest that is not 64 lower-case hex
// characters, and a payload of no bytes or past 64 MiB, are refused.
//
// What it costs when this fails: a payload is found under a name that is not
// its hash, or the same bytes are kept twice.
func TestDuckDBKeepsContentOnceByItsDigest(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	payload := bytes.Repeat([]byte("a tool's output "), 4096)
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	for range 2 {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO content (digest, bytes) VALUES (?, ?) ON CONFLICT DO NOTHING`, digest, payload); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	var got []byte
	if err := db.QueryRowContext(t.Context(), `SELECT count(*), any_value(bytes) FROM content`).Scan(&n, &got); err != nil {
		t.Fatal(err)
	}
	if back := sha256.Sum256(got); n != 1 || hex.EncodeToString(back[:]) != digest {
		t.Errorf("after two puts of one payload content holds %d rows, whose bytes hash to %x, want 1 hashing to %s", n, back, digest)
	}

	big := make([]byte, 64<<20+1)
	for _, c := range []struct {
		why    string
		digest string
		bytes  []byte
	}{
		{"an upper-case digest", strings.ToUpper(digest), []byte("x")},
		{"a digest with a letter past f", strings.Repeat("g", 64), []byte("x")},
		{"a digest of 63 characters", digest[:63], []byte("x")},
		{"no bytes", strings.Repeat("0", 64), []byte{}},
		{"a payload past 64 MiB", strings.Repeat("1", 64), big},
	} {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO content (digest, bytes) VALUES (?, ?)`, c.digest, c.bytes); err == nil {
			t.Errorf("content took %s", c.why)
		}
	}
}
