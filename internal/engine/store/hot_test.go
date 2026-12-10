//go:build cgo

package store

import (
	"database/sql"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The intake's hot statements are prepared once on a connection, and a
// session's thirty work pieces are put as rows, each running to the next,
// in two statements, not sixty.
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
	hotRuns := int64(1) // the session's row: the work's pieces are one statement of rows and one of ends
	if prepared > 3*conns || prepared+reused < hotRuns {
		t.Errorf("hot statements prepared %d times and reused %d times over %d connections, want at most %d prepared (3 a connection) and %d runs in all",
			prepared, reused, conns, 3*conns, hotRuns)
	}
}

// Work pieces put in two notes, the later ones first, are the chain the
// pieces say: each row runs to the next of its kind and the last to none, a
// kind's rows never touching another's, whatever order the notes come in.
//
// What it costs when this fails: the work of a session is closed at the
// wrong time, and a ticket's cost is counted against the wrong piece.
func TestWorkPutOutOfOrderIsOneChain(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	put := func(file string, to int64, work ...transcriptfact.Work) {
		facts := transcriptfact.Facts{Sessions: []transcriptfact.Session{{ID: "s-1", Kind: transcriptfact.Main, StartedAt: at}}, Work: work}
		id := transcriptfact.Named("", "/box/"+file, to, []byte(file))
		id.Machine = "box"
		note := spec.FactNote{ID: id, Path: "/box/" + file, To: to, Format: viewRead().Format, Facts: facts}
		if _, err := w.PutFacts(t.Context(), "acme", []spec.FactNote{note}, nil); err != nil {
			t.Fatal(err)
		}
	}
	piece := func(how string, minute int, off int64) transcriptfact.Work {
		return transcriptfact.Work{Session: "s-1", How: how, Ticket: "acme/app#1", At: at.Add(time.Duration(minute) * time.Minute), Offset: off}
	}
	put("b.jsonl", 10, piece(transcriptfact.Branch, 30, 1), piece(transcriptfact.Branch, 40, 2), piece(transcriptfact.Dispatch, 35, 3))
	put("a.jsonl", 20, piece(transcriptfact.Branch, 10, 1), piece(transcriptfact.Branch, 20, 2), piece(transcriptfact.Branch, 20, 3))
	rows, err := w.s.db.QueryContext(t.Context(), `SELECT how, epoch(from_at)::BIGINT, epoch(to_at)::BIGINT FROM work ORDER BY how, from_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var how string
		var from int64
		var to sql.NullInt64
		if err := rows.Scan(&how, &from, &to); err != nil {
			t.Fatal(err)
		}
		next := "none"
		if to.Valid {
			next = time.Unix(to.Int64, 0).UTC().Format("15:04")
		}
		got = append(got, how+" "+time.Unix(from, 0).UTC().Format("15:04")+" to "+next)
	}
	want := []string{"branch 09:10 to 09:20", "branch 09:20 to 09:30", "branch 09:30 to 09:40", "branch 09:40 to none", "dispatch 09:35 to none"}
	if len(got) != len(want) {
		t.Fatalf("work rows %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("work rows %q, want %q", got, want)
			break
		}
	}
}
