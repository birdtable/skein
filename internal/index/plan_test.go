package index

import (
	"database/sql"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// golden holds got to testdata/name; SKEIN_GOLDEN=write (make goldens)
// writes it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p) //nolint:gosec // the test's own
	if err != nil {
		t.Fatalf("%v (SKEIN_GOLDEN=write go test writes it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from what the index made; SKEIN_GOLDEN=write go test writes it again. Got:\n%s", p, got)
	}
}

// The schema and every view are what the design says, held by a golden
// file a person reads in review.
//
// What it costs when this fails: a column renamed in passing breaks every
// notebook and query built on the views, with no version raised.
func TestTheSchemaIsItsGoldenFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open(t, dir)
	db := raw(t, dir)
	var b strings.Builder
	for _, p := range []string{"application_id", "user_version", "auto_vacuum", "journal_mode"} {
		var v string
		if err := db.QueryRowContext(ctx, "PRAGMA "+p).Scan(&v); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "PRAGMA %s = %s;\n", p, v)
	}
	rows, err := db.QueryContext(ctx, `SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY type = 'view', type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		b.WriteString(s + ";\n\n")
	}
	golden(t, "schema.sql", b.String())
}

// fixture loads about 100k calls and actions over 400 sessions, with
// prompts, messages, events, minutes, work and 3,000 NOW lines, straight in SQL, and analyses them:
// an empty table's plan is not a full one's.
func fixture(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db := raw(t, dir)
	// One connection loads it all, unsynced, with a cache that holds the
	// calls and their indexes, and puts the index's own settings back.
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	base := ms(t0)
	for _, s := range []string{
		"PRAGMA foreign_keys = OFF",
		"PRAGMA cache_size = -262144",
		"PRAGMA synchronous = OFF",
		fmt.Sprintf(`INSERT INTO sources (id, machine, kind, dev, ino, head_len, head_sum, path, first_read_at, last_read_at)
		 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 401)
		 SELECT i, 'box', 'transcript', 1, i, 1024, x'00', '/h/' || i, %d, %d FROM n`, base, base),
		fmt.Sprintf(`INSERT INTO sessions (id, machine, kind, source_id, project, agent, parent_session_id, started_at)
		 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 400)
		 SELECT 's' || i, 'box', CASE WHEN i %% 4 = 0 THEN 'subagent' ELSE 'main' END, i, '/work/acme', 'agent-' || (i %% 9),
		        CASE WHEN i %% 4 = 0 THEN 's' || (i - 1) END, %d + i * 1000 FROM n`, base),
		fmt.Sprintf(`INSERT INTO prompts (id, session_id, at, origin, source_id, at_offset)
		 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10000)
		 SELECT printf('p%%06d', i), 's' || (i %% 400 + 1), %d + i * 25000, 'human', i %% 400 + 1, i FROM n`, base),
		// in session order, with ids in that order too, so the key and the
		// session indexes are appended to and not written at random
		fmt.Sprintf(`INSERT INTO calls (id, session_id, seq, prompt_id, at, model, tokens_in, tokens_out, cache_read, source_id, at_offset)
		 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 100000)
		 SELECT printf('c%%06d', i %% 400 * 1000 + i / 400), 's' || (i %% 400 + 1), i, printf('p%%06d', i / 10 + 1), %d + i * 2500,
		        'claude-' || (i %% 3), 10, 20, 300, i %% 400 + 1, i * 100 FROM n ORDER BY i %% 400, i`, base),
		`INSERT INTO actions (id, call_id, session_id, at, tool, target_sum, ok, result_bytes, source_id, at_offset)
		 SELECT 'a' || substr(id, 2), id, session_id, at, CASE seq % 3 WHEN 0 THEN 'Read' WHEN 1 THEN 'Bash' ELSE 'Edit' END,
		        randomblob(4), seq % 7 <> 0, 100, source_id, at_offset + 50 FROM calls`,
		fmt.Sprintf(`INSERT INTO events (source_id, at_offset, at, session, kind)
		 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 50000)
		 SELECT 401, i, %d + i * 5000, 's' || (i %% 400 + 1), 'Stop' FROM n`, base),
		`INSERT INTO messages (action_id, bytes, to_name) SELECT id, 100, 'hub' FROM actions WHERE rowid % 10 = 0`,
		// minutes_v's rows, built straight: a session's calls are 1,000 s
		// apart and its prompts 10,000 s, so each call is its minute's only
		// one, with its one action, and each prompt its minute's on model ''.
		// The view's four groupings and joins over 100k calls took 8 s.
		`INSERT INTO minutes (session_id, minute_at, model, tokens_in, tokens_out, thinking, cache_read, cache_write,
		                      calls, actions, errors, context_max)
		 SELECT c.session_id, c.at / 60000 * 60000, c.model, c.tokens_in, c.tokens_out, c.thinking_out, c.cache_read,
		        c.cache_5m + c.cache_1h, 1, 1, a.ok = 0, c.tokens_in + c.cache_read + c.cache_5m + c.cache_1h
		   FROM calls c JOIN actions a ON a.call_id = c.id`,
		`INSERT INTO minutes (session_id, minute_at, prompts) SELECT session_id, at / 60000 * 60000, 1 FROM prompts`,
		fmt.Sprintf(`INSERT INTO work (session_id, how, from_at, ticket, source_id, at_offset)
		 SELECT id, 'branch', started_at, 'acme/skein#' || (rowid %% 50), source_id, 0 FROM sessions WHERE kind = 'main'`),
		fmt.Sprintf(`INSERT INTO now_lines (source_id, at_offset, at, project, agent, ticket)
		 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
		 SELECT 401, i, %d + i * 130, '/work/acme', 'agent-' || (i %% 9), CASE WHEN i %% 5 <> 0 THEN 'acme/skein#' || (i %% 70) END FROM n`, base),
		`INSERT INTO now_work SELECT * FROM now_work_v`,
		`INSERT INTO checkpoints (source_id, format, state, state_sum) SELECT id, 7, x'00', x'00' FROM sources`,
		"ANALYZE",
		"PRAGMA cache_size = -4000",
		"PRAGMA synchronous = NORMAL",
	} {
		if _, err := c.ExecContext(ctx, s); err != nil {
			t.Fatalf("%.80s: %v", s, err)
		}
	}
	return db
}

// keepStats copies the stats fixture's ANALYZE wrote, for stale to put
// back: the same stats a full ANALYZE writes again over rows nothing has
// changed, without reading 100,000 calls each time.
func keepStats(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, s := range []string{
		"CREATE TABLE stat1_kept AS SELECT * FROM sqlite_stat1",
		"CREATE TABLE stat4_kept AS SELECT * FROM sqlite_stat4",
	} {
		if _, err := db.ExecContext(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// dropStats puts back the stats keepStats kept, which a full ANALYZE
// writes again over rows nothing has changed, and drops the copies, so the
// views' plans read the stats of the rows.
func dropStats(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, s := range []string{
		"DELETE FROM sqlite_stat1", "INSERT INTO sqlite_stat1 SELECT * FROM stat1_kept",
		"DELETE FROM sqlite_stat4", "INSERT INTO sqlite_stat4 SELECT * FROM stat4_kept",
		"DROP TABLE stat1_kept", "DROP TABLE stat4_kept", "ANALYZE sqlite_schema",
	} {
		if _, err := db.ExecContext(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// stale has table's stats say it holds a fiftieth of its rows, as an
// index's do after it grew past its last ANALYZE, and the rest as they
// are, the stats keepStats kept, and has db's connections plan by them.
func stale(t *testing.T, db *sql.DB, table string) {
	t.Helper()
	for _, s := range []string{
		"DELETE FROM sqlite_stat1",
		"INSERT INTO sqlite_stat1 SELECT * FROM stat1_kept",
		"DELETE FROM sqlite_stat4",
		"INSERT INTO sqlite_stat4 SELECT * FROM stat4_kept",
		"DELETE FROM sqlite_stat4 WHERE tbl = '" + table + "'",
		// a stat is the rows, then the rows per key for each column of the
		// index: each is said to be a fiftieth; a word such as unordered
		// stays
		`UPDATE sqlite_stat1 SET stat = (
		   WITH RECURSIVE w(rest, out) AS (SELECT stat || ' ', '' UNION ALL
		     SELECT substr(rest, instr(rest, ' ') + 1),
		            out || CASE WHEN substr(rest, 1, instr(rest, ' ') - 1) GLOB '[0-9]*'
		                        THEN max(1, CAST(substr(rest, 1, instr(rest, ' ') - 1) AS INTEGER) / 200)
		                        ELSE substr(rest, 1, instr(rest, ' ') - 1) END || ' '
		       FROM w WHERE rest <> '')
		   SELECT rtrim(out) FROM w WHERE rest = '')
		 WHERE tbl = '` + table + "'",
		"ANALYZE sqlite_schema",
	} {
		if _, err := db.ExecContext(ctx, s); err != nil {
			t.Fatalf("%.80s: %v", s, err)
		}
	}
}

// The statements a read or a round runs, by name, with arguments a plan
// can be asked for.
var plans = map[string]string{
	"resume": stResume, "latest": stLatest, "latest at": stLatestAt, "usage": stUsage, "usage calls": stUsageCalls, "sessions": stSessions,
	"actions": stActions, "events of": stEventsOf, "events all": stEventsAll, "explain call": stExplainCall,
	"explain action": stExplainAction, "explain prompt": stExplainPrompt, "source find": stSourceFind,
	"minutes clear": stMinutesClear, "minutes fill": stMinutesFill, "settle call": stSettleCall, "settle prompt": stSettlePrompt,
	"events expire": stEventsExpire, "old sessions": stOldSessions, "unlink prompts": stUnlinkPrompts, "drop calls": stDropCalls,
	"drop prompts": stDropPrompts, "drop failures": stDropFailures, "drop compactions": stDropCompactions,
	"drop received": stDropReceived, "drop backgrounds": stDropBackgrounds,
	"past minutes": stPastMinutes, "past steps": stPastSteps, "past sent": stPastSent, "past received": stPastReceived,
	"past compactions": stPastCompactions, "past starts": stPastStarts, "past mcp": stPastMCP, "past backgrounds": stPastBackgrounds,
	"session agent": stSessionAgent, "now work clear": stNowWorkClear, "now work fill": stNowWorkFill,
	// the writes and the small lookups, so a statement sql.go declares has a plan here
	// (TestEveryStatementInSQLHasAPlan)
	"has column": stHasColumn, "meta set": stMetaSet, "meta get": stMetaGet, "source upsert": stSourceUpsert,
	"source retire": stSourceRetire, "source advance": stSourceAdvance, "session": stSession, "session stub": stSessionStub,
	"total": stTotal, "prompt": stPrompt, "call": stCall, "action": stAction, "message": stMessage, "received": stReceived,
	"background": stBackground, "start": stStart, "event": stEvent, "compaction": stCompaction, "failure": stFailure,
	"work close": stWorkClose, "work": stWork, "outcome": stOutcome, "commit": stCommit, "pr": stPR,
	"skein action": stSkeinAction, "job take": stJobTake, "now line": stNowLine, "checkpoint": stCheckpoint, "checkpoint drop": stCheckpointDrop,
	"sources live": stSourcesLive, "sources live first": stSourcesLiveFirst, "data version": stDataVersion,
	"roots": stRoots, "drop swept": stDropSwept,
	"forge call": stForgeCall, "forge spenders": stForgeSpenders, "forge calls expire": stForgeCallsExpire,
	// a ticket's card reads its calls through call_ticket_v, as measured
	"ticket calls": `SELECT call_id, how FROM call_ticket_v WHERE ticket = :ticket`,
}

// fullScan is a plan line that reads one of the fact tables whole. A plan
// names a table by its alias where the statement gives one.
var (
	fullScan = regexp.MustCompile(`^SCAN (calls|actions|messages|events|minutes|received|backgrounds|prompts|now_lines|now_work|c|a|e|m|n)\b`)
	ownRows  = regexp.MustCompile(`^(?:MATERIALIZE|CO-ROUTINE) (\w+)`)
)

// args fills every named parameter of q with a value of its kind.
func args(q string) []any {
	var out []any
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`:([a-z_][a-z_0-9]*)`).FindAllStringSubmatch(q, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		var v any = "s7"
		switch m[1] {
		case "sessions", "ids":
			v = `["s7"]`
		case "from", "lo", "since", "cut", "dev", "ino", "bucket":
			v = ms(t0)
		case "to", "hi", "limit", "n", "at":
			v = ms(t0.Add(time.Hour))
		case "project", "agent", "model":
			v = ""
		}
		out = append(out, sql.Named(m[1], v))
	}
	return out
}

// Every statement sql.go declares is in the plans map, so the scan test above
// cannot pass for want of looking at it: a statement added to sql.go
// with no entry there is read by no plan.
//
// What it costs when this fails: a new statement that scans a fact table is
// never planned, and the first sign is a read that takes seconds on a year of
// a busy machine's calls.
func TestEveryStatementInSQLHasAPlan(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	sqlFile, err := parser.ParseFile(fset, "sql.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	testFile, err := parser.ParseFile(fset, "plan_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, v := range valueSpecs(sqlFile) {
		for _, n := range v.Names {
			if len(n.Name) > 2 && strings.HasPrefix(n.Name, "st") && n.Name[2] >= 'A' && n.Name[2] <= 'Z' {
				declared = append(declared, n.Name)
			}
		}
	}
	planned := plannedNames(testFile)
	if len(declared) < 60 || len(planned) < 60 {
		t.Fatalf("read %d statements in sql.go and %d in plans: the test lost its way", len(declared), len(planned))
	}
	for _, name := range declared {
		if !planned[name] {
			t.Errorf("%s is declared in sql.go and has no entry in plans: add it, so its plan is held", name)
		}
	}
}

// valueSpecs are the const and var specs a file declares at its top level.
func valueSpecs(f *ast.File) []*ast.ValueSpec {
	var out []*ast.ValueSpec
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok {
			for _, sp := range g.Specs {
				if v, ok := sp.(*ast.ValueSpec); ok {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// plannedNames are the statements the plans map names as values.
func plannedNames(f *ast.File) map[string]bool {
	planned := map[string]bool{}
	for _, v := range valueSpecs(f) {
		if len(v.Names) != 1 || v.Names[0].Name != "plans" || len(v.Values) != 1 {
			continue
		}
		lit, ok := v.Values[0].(*ast.CompositeLit)
		if !ok {
			continue
		}
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Value.(*ast.Ident); ok {
					planned[id.Name] = true
				}
			}
		}
	}
	return planned
}

// No read, and no statement a round runs per file, scans
// calls, actions, events or minutes whole, over a fixture of 100k calls;
// the views' plans are golden.
//
// What it costs when this fails: a read that was instant on a test's ten
// rows takes seconds on a year of a busy machine's calls.
//
// It runs in make test and not under the race detector: a plan holds
// nothing about goroutines, and the 100k rows are 194 s there.
func TestNoStatementScansAFactTable(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("loads 100k calls")
	}
	if raceOn {
		t.Skip("a query plan, 40 times slower under the race detector; make test runs it")
	}
	dir := t.TempDir()
	open(t, dir)
	db := fixture(t, dir)
	keepStats(t, db)
	db.SetMaxOpenConns(1) // the stats a connection plans by are those it last loaded
	plan := func(q string) []string {
		rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+q, args(q)...)
		if err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			out = append(out, detail)
		}
		return out
	}
	scans := func(when string) {
		for name, q := range plans {
			lines := plan(q)
			// a CTE the plan materialises, or runs as a co-routine, is the
			// statement's own few rows, whatever it is named
			own := map[string]bool{}
			for _, line := range lines {
				if m := ownRows.FindStringSubmatch(line); m != nil {
					own[m[1]] = true
				}
			}
			for _, line := range lines {
				if m := fullScan.FindStringSubmatch(line); m != nil && !own[m[1]] {
					t.Errorf("%s, %s: %s\n%s", name, when, line, strings.Join(lines, "\n"))
				}
			}
		}
	}
	scans("with the stats of the rows")
	// The index's stats are as old as its last PRAGMA optimize, so a table
	// can have grown far past them: the live index's said 170 messages of
	// 8,542, and the past sent read every message for each file.
	// Each fact table in turn is said to hold a fiftieth of its rows.
	for _, table := range []string{"calls", "actions", "messages", "prompts", "events", "minutes", "received", "backgrounds", "now_lines", "now_work"} {
		stale(t, db, table)
		scans("with " + table + "'s stats from a fiftieth of its rows")
	}
	dropStats(t, db)
	var b strings.Builder
	for _, v := range []string{"work_v", "subagent_ticket_v", "call_ticket_v", "call_cost_v", "calls_v", "action_cost_v",
		"minutes_v", "ticket_outcome_v", "trace_v"} {
		fmt.Fprintf(&b, "-- %s\n%s\n\n", v, strings.Join(plan("SELECT * FROM "+v), "\n"))
	}
	golden(t, "views.plan", b.String())
}

// A session idle past keep_days loses its detail rows, a
// batch to a transaction, and keeps its row, its minutes and its totals;
// every key still holds. Deleting a prompt looks up the calls that name it,
// and deleting an action the prompts it delivered, which is why sql.go's
// childIndexes exist.
//
// What it costs when this fails: the hourly upkeep fails a deferred key at
// its commit and never deletes anything, or deletes what it must keep.
func TestRetentionDropsDetailAndKeepsSessionsMinutesAndKeys(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	o := opts()
	o.KeepDays = 30
	o.Now = func() time.Time { return t0.AddDate(0, 2, 0) }
	x, err := Open(ctx, dir, o)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, p, []byte("abc"))
	f := session("old", 50, t0)
	// a prompt the session's own SendMessage delivered: its action goes first
	f.Prompts = append(f.Prompts, fact.Prompt{ID: "old-p2", Session: "old", Origin: "peer", FromAction: "old-c3-a", At: t0.Add(time.Hour), Offset: 9})
	f.Events = append(f.Events, fact.Event{Session: "old", Kind: "Stop", At: t0})
	f.Totals = append(f.Totals, fact.Total{Session: "old", Model: "claude-x", In: 1, At: t0})
	// 2.1's: a session's received messages and backgrounds go with it; a start stays, as its source does
	f.Messages = append(f.Messages, fact.Message{Action: "old-c3-a", Bytes: 5, MsgID: "m1"})
	f.Received = append(f.Received, fact.Received{Session: "old", TextSum: "k", At: t0, LineBytes: 9, Offset: 9})
	f.Backgrounds = append(f.Backgrounds, fact.Background{Action: "old-c4-a", Session: "old", Kind: "shell", Status: "launched", At: t0, Offset: 450})
	f.Starts = append(f.Starts, fact.Start{At: t0, Offset: 0})
	if _, err := x.Round(ctx, Budget{}, func(tx Tx) error { return tx.Advance(id, p, Position{}, 3, nil, f) }); err != nil {
		t.Fatal(err)
	}
	db := raw(t, dir)
	for q, want := range map[string]int{
		"SELECT count(*) FROM calls": 0, "SELECT count(*) FROM actions": 0, "SELECT count(*) FROM prompts": 0,
		"SELECT count(*) FROM events": 0, "SELECT count(*) FROM sessions": 1, "SELECT sum(calls) FROM minutes": 50,
		"SELECT count(*) FROM session_totals": 1, "SELECT count(*) FROM pragma_foreign_key_check": 0,
		"SELECT count(*) FROM meta WHERE key = 'upkeep_at'": 1, "SELECT count(*) FROM messages": 0,
		"SELECT count(*) FROM received": 0, "SELECT count(*) FROM backgrounds": 0, "SELECT count(*) FROM starts": 1,
	} {
		if got := count(t, db, q); got != want {
			t.Errorf("%s: %d, want %d", q, got, want)
		}
	}
}
