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

// skein fleet usage's read holds its memory to what the week and the open items
// need, whatever the fleet's history holds: a fleet with two months of
// calls and tool calls, every item of them merged, answers inside a
// database bound to 64 MiB with nowhere to spill.
//
// What it costs when this fails: each skein fleet usage call raises the Engine by
// the history's hash tables, and the footprint keeps the high-water mark
// after the call returns.
func TestUsageReadIsBoundedByTheWeekNotTheHistory(t *testing.T) {
	t.Parallel()
	to := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	db := filledDB(t, "64MiB", to, fleetShape{sessions: 240, apart: 6 * time.Hour, merged: 239})
	got, err := usageOf(t.Context(), db, spec.UsageAsk{Project: "acme", Day: to.Add(-12 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to})
	if err != nil {
		t.Fatalf("the read needs more than the week's memory: %v", err)
	}
	if len(got.Agents) == 0 || len(got.Kinds) == 0 || len(got.Items) != 1 {
		t.Fatalf("the week's agents, kinds and the one open item, got %d agents, %d kinds, %d items", len(got.Agents), len(got.Kinds), len(got.Items))
	}
}

// skein fleet usage's read of a busy week holds DuckDB to 32 MiB: a week of 70
// sessions two hours apart, 1500 calls each with a tool call, every item
// still open and every fifth session a subagent of the one before. The read
// streams the rows in order and keeps only the totals, so what DuckDB
// holds is a scan's, not every window and join of the record's views at
// once, which need 128 to 256 MiB for a week this size.
//
// What it costs when this fails: one skein fleet usage call on a fleet this size
// raises the Engine's footprint by about 190 MB, which macOS keeps after
// the call returns (DuckDB's freed blocks, 90% of the malloc zone).
func TestUsageReadOfABusyWeekStaysUnder32MiB(t *testing.T) {
	t.Parallel()
	to := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	db := filledDB(t, "32MiB", to, fleetShape{sessions: 70, apart: 2 * time.Hour, subagentEvery: 5})
	got, err := usageOf(t.Context(), db, spec.UsageAsk{Project: "acme", Day: to.Add(-24 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to})
	if err != nil {
		t.Fatalf("the read needs more than a scan's memory: %v", err)
	}
	if len(got.Agents) != 12 || len(got.Kinds) != 12 || len(got.Items) != 70 {
		t.Fatalf("12 agents, their kinds and the 70 open items (14 of them a subagent's parent's), got %d agents, %d kinds, %d items", len(got.Agents), len(got.Kinds), len(got.Items))
	}
}

// fleetShape is a made-up fleet's history: sessions started apart ending at
// to, 1500 calls each with a tool call, each session's NOW line on an item
// of its own, the first merged items merged, and every subagentEvery-th
// session a subagent of the session before it, spawned by its tool call.
type fleetShape struct {
	sessions      int
	apart         time.Duration
	merged        int
	subagentEvery int
}

// filledDB writes shape's history ending at to into a database of its own,
// then opens it bound to memory with nowhere to spill.
func filledDB(t *testing.T, memory string, to time.Time, shape fleetShape) *sql.DB {
	t.Helper()
	dir := isolate.TempDir(t)
	path := dir + "/usage.duckdb"
	fill(t, path, to, shape)
	return tightDB(t, dir, path, memory)
}

func fill(t *testing.T, path string, to time.Time, shape fleetShape) {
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
	first := to.Add(-time.Duration(shape.sessions) * shape.apart).UTC()
	every := shape.subagentEvery
	if every == 0 {
		every = shape.sessions + 1
	}
	apart := int64(shape.apart / time.Minute)
	stmts := []string{
		src,
		`INSERT INTO sessions (id, machine, kind, parent_session_id, project, agent, started_at, ended_at, source_id)
		 SELECT 's' || i, 'box', CASE WHEN i > 0 AND i % ? = 0 THEN 'subagent' ELSE 'main' END,
		        CASE WHEN i > 0 AND i % ? = 0 THEN 's' || (i - 1) END, 'acme', 'builder-' || (i % 12),
		        ?::TIMESTAMPTZ + i * ? * INTERVAL 1 MINUTE, ?::TIMESTAMPTZ + (i + 1) * ? * INTERVAL 1 MINUTE - INTERVAL 1 MINUTE, 1
		   FROM range(?) r(i)`,
		`INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out, cache_read, cache_write, machine, source_id, at_offset)
		 SELECT 'c' || i || '-' || j, 's' || i, j, ?::TIMESTAMPTZ + i * ? * INTERVAL 1 MINUTE + j * INTERVAL 1 SECOND,
		        'opus', 10, 20, 30, 5, 'box', 1, i * 1500 + j FROM range(?) r(i), range(1500) q(j)`,
		`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, result_bytes, spawned_session_id, source_id, at_offset)
		 SELECT 'a' || id, id, session_id, "at", 'Bash', 100,
		        CASE WHEN seq = 0 THEN (SELECT x.id FROM sessions x WHERE x.parent_session_id = api_calls.session_id) END, 2, at_offset FROM api_calls`,
		`INSERT INTO now_work (session_id, project, agent, from_at, to_at, ticket, source_id, at_offset)
		 SELECT id, project, agent, started_at, ended_at, 'item-' || substr(id, 2), 3, 0 FROM sessions WHERE parent_session_id IS NULL`,
		`INSERT INTO outcomes (ticket, "at", kind, machine, source_id, at_offset)
		 SELECT 'item-' || i, ?::TIMESTAMPTZ, 'merged', 'box', 4, i FROM range(?) r(i)`,
		`CHECKPOINT`,
	}
	args := [][]any{nil, {every, every, first, apart, first, apart, shape.sessions}, {first, apart, shape.sessions}, nil, nil, {to, shape.merged}, nil}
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
	set := offline([]string{dir}, testShare(memory))
	set = slices.Insert(set, 1, "SET temp_directory = ''") // before external access is off, which locks it
	c, err := newConnector(context.WithoutCancel(t.Context()), path, set)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(c)
	t.Cleanup(func() { _ = db.Close() })
	return db
}
