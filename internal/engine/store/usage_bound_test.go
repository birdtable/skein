//go:build cgo

package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// skein usage's read holds its memory to what the week and the open items
// need, whatever the fleet's history holds: a fleet with two months of
// calls and tool calls, every item of them merged, answers inside a
// database bound to 64 MiB with nowhere to spill. The week's tokens by kind
// window the week's tool calls alone, and the item read joins the calls of
// the sessions that worked an open item alone.
//
// What it costs when this fails: each skein usage call raises the Engine by
// the history's hash tables (97 MiB on a live fleet of two weeks), and the
// footprint keeps the high-water mark after the call returns.
func TestUsageReadIsBoundedByTheWeekNotTheHistory(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := dir + "/usage.duckdb"
	to := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	fillHistory(t, path, to)
	db := tightDB(t, dir, path, "64MiB")
	got, err := usageOf(t.Context(), db, spec.UsageAsk{Project: "acme", Day: to.Add(-12 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to})
	if err != nil {
		t.Fatalf("the read needs more than the week's memory: %v", err)
	}
	if len(got.Agents) == 0 || len(got.Kinds) == 0 || len(got.Items) != 1 {
		t.Fatalf("the week's agents, kinds and the one open item, got %d agents, %d kinds, %d items", len(got.Agents), len(got.Kinds), len(got.Items))
	}
}

// fillHistory writes a fleet's two months to path: 240 sessions six hours
// apart, 1500 calls each with a tool call, each session's NOW line on an
// item of its own, every item merged but the last session's.
func fillHistory(t *testing.T, path string, to time.Time) {
	t.Helper()
	db, err := connect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := closeOnce(db); err != nil {
			t.Error(err)
		}
	}()
	src, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	first := to.Add(-60 * 24 * time.Hour).UTC()
	stmts := []string{
		src,
		`INSERT INTO sessions (id, machine, kind, project, agent, started_at, ended_at, source_id)
		 SELECT 's' || i, 'box', 'main', 'acme', 'builder-' || (i % 12), ?::TIMESTAMPTZ + i * INTERVAL 6 HOUR,
		        ?::TIMESTAMPTZ + i * INTERVAL 6 HOUR + INTERVAL 5 HOUR, 1 FROM range(240) r(i)`,
		`INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out, cache_read, cache_write, machine, source_id, at_offset)
		 SELECT 'c' || i || '-' || j, 's' || i, j, ?::TIMESTAMPTZ + i * INTERVAL 6 HOUR + j * INTERVAL 10 SECOND,
		        'opus', 10, 20, 30, 5, 'box', 1, i * 1500 + j FROM range(240) r(i), range(1500) q(j)`,
		`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, result_bytes, source_id, at_offset)
		 SELECT 'a' || id, id, session_id, "at", 'Bash', 100, 2, at_offset FROM api_calls`,
		`INSERT INTO now_work (session_id, project, agent, from_at, to_at, ticket, source_id, at_offset)
		 SELECT id, project, agent, started_at, ended_at, 'item-' || substr(id, 2), 3, 0 FROM sessions`,
		`INSERT INTO outcomes (ticket, "at", kind, machine, source_id, at_offset)
		 SELECT 'item-' || i, ?::TIMESTAMPTZ, 'merged', 'box', 4, i FROM range(239) r(i)`,
		`CHECKPOINT`,
	}
	args := [][]any{nil, {first, first}, {first}, nil, nil, {to}, nil}
	for i, q := range stmts {
		if _, err := db.ExecContext(t.Context(), q, args[i]...); err != nil {
			t.Fatalf("fill the history: %v", err)
		}
	}
}

// tightDB opens path, in dir, as the store does, but bound to memory and with
// nowhere to spill, so a read that needs more than memory fails.
func tightDB(t *testing.T, dir, path, memory string) *sql.DB {
	t.Helper()
	set := offline([]string{dir}, memory)
	set = slices.Insert(set, 1, "SET temp_directory = ''") // before external access is off, which locks it
	c, err := newConnector(context.WithoutCancel(t.Context()), path, set)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(c)
	t.Cleanup(func() { _ = db.Close() })
	return db
}
