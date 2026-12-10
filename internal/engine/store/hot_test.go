//go:build cgo

package store

import (
	"database/sql"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The intake's work pieces run from statements prepared once on a
// connection: a put of a session's thirty pieces prepares each hot statement
// at most once a connection and runs the rest from there, and the work rows
// are what the pieces say, each running to the next.
//
// What it costs when this fails: DuckDB parses, binds and plans each piece's
// two statements again every time, which was most of what the intake spent,
// and the writer is held that much longer behind every request.
func TestTheIntakesHotStatementsArePreparedOnceAConnection(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	const pieces = 30
	facts := transcriptfact.Facts{Sessions: []transcriptfact.Session{{ID: "s-1", Kind: transcriptfact.Main, StartedAt: at}}}
	for i := range pieces {
		facts.Work = append(facts.Work, transcriptfact.Work{Session: "s-1", How: transcriptfact.Branch,
			Ticket: "acme/app#" + string(rune('a'+i%26)), At: at.Add(time.Duration(i+1) * time.Minute), Offset: int64(100 + i)})
	}
	id := transcriptfact.Named("", "/box/s-1.jsonl", 4096, []byte("s-1"))
	id.Machine = "box"
	note := spec.FactNote{ID: id, Path: "/box/s-1.jsonl", To: 4096, Format: viewRead().Format, Facts: facts}
	if _, err := w.PutFacts(t.Context(), "acme", []spec.FactNote{note}, nil); err != nil {
		t.Fatal(err)
	}

	rows, err := w.s.db.QueryContext(t.Context(), `SELECT from_at, to_at FROM work WHERE session_id = 's-1' ORDER BY from_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var from time.Time
		var to sql.NullTime
		if err := rows.Scan(&from, &to); err != nil {
			t.Fatal(err)
		}
		n++
		want := at.Add(time.Duration(n+1) * time.Minute)
		if n == pieces && to.Valid || n < pieces && (!to.Valid || !to.Time.Equal(want)) {
			t.Errorf("piece %d from %s runs to %v, want %s (none for the last)", n, from, to, want)
		}
	}
	if n != pieces {
		t.Errorf("%d work rows, want %d", n, pieces)
	}

	conns := int64(w.s.db.Stats().OpenConnections)
	prepared, reused := w.s.hot.prepared.Load(), w.s.hot.reused.Load()
	hotRuns := int64(2*pieces + 1) // the pieces' pairs and the session's row
	if prepared > 3*conns || prepared+reused < hotRuns {
		t.Errorf("hot statements prepared %d times and reused %d times over %d connections, want at most %d prepared (3 a connection) and %d runs in all",
			prepared, reused, conns, 3*conns, hotRuns)
	}
}
