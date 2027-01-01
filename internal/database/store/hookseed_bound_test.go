//go:build cgo

package store

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// The first read of a fleet's hook state holds the rows it picks and not
// the days it picks them from: 40,000 events of about a kilobyte of data
// each, 40 sessions' latest of 2 kinds picked inside a database bound to
// 32 MiB with nowhere to spill.
//
// What it costs when this fails: the first status read after the database
// starts sorts eight days of events, their data with them, and a fleet whose
// days are larger than the limit has the read refused.
func TestTheHookStatesFirstReadHoldsNotTheDaysItReads(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := dir + "/hooks.duckdb"
	now := time.Now()
	db, err := connect(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	src, err := ddl.Render(ddl.DuckDB, record.Tables())
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{sql: src},
		{`INSERT INTO events (id, "at", session_id, project, agent, kind, src, fields)
			SELECT 'e' || i, ?::TIMESTAMPTZ - i * INTERVAL 10 SECOND, 's' || (i % 40), 'acme', 'builder-' || (i % 40),
				CASE WHEN (i // 40) % 2 = 0 THEN 'tool.after' ELSE 'turn.end' END, 'hook',
				json_object('why', 'w' || i, 'text', array_to_string([md5(i::VARCHAR || '-' || j::VARCHAR) FOR j IN range(32)], ''))
			FROM range(40000) t(i)`, []any{now.UTC()}},
		{sql: `CHECKPOINT`},
	} {
		if _, err := db.ExecContext(t.Context(), q.sql, q.args...); err != nil {
			t.Fatalf("fill the events: %v", err)
		}
	}
	if err := closeOnce(db); err != nil {
		t.Fatal(err)
	}
	w := &Writer{s: &Store{db: tightDB(t, dir, path, "32MiB")}}
	if err := w.seedHooks(t.Context(), "acme", now); err != nil {
		t.Fatalf("the read needs more than the rows it picks: %v", err)
	}
	held := w.hooks.fleet("acme").sessions
	if len(held) != 40 || held["s0"]["tool.after"].last.why != "w0" || held["s0"]["turn.end"].named.why != "w40" {
		t.Errorf("%d sessions held, s0's %+v: want 40, and the latest event of each kind", len(held), held["s0"])
	}
}
