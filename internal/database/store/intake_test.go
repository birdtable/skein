//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// longNote is one transcript's note of calls replies, each with a tool
// call, as a long session's first read gives it.
func longNote(calls int) spec.FactNote {
	at := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	var f transcriptfact.Facts
	f.Sessions = []transcriptfact.Session{{ID: "s1", Kind: transcriptfact.Main, StartedAt: at}}
	ok := true
	for i := range calls {
		off := int64(i) * 2048
		f.Calls = append(f.Calls, transcriptfact.Call{ID: fmt.Sprintf("c%d", i), Session: "s1", Seq: int64(i), At: at.Add(time.Duration(i) * time.Second),
			Model: "claude-opus-5-5", In: 1_000, Out: 50, Offset: off})
		f.Actions = append(f.Actions, transcriptfact.Action{ID: fmt.Sprintf("a%d", i), Call: fmt.Sprintf("c%d", i), Session: "s1",
			At: at.Add(time.Duration(i) * time.Second), Tool: "Bash", OK: &ok, Offset: off + 1024})
	}
	size := int64(calls) * 2048
	id := transcriptfact.Named("", "projects/acme/s1.jsonl", size, []byte(`{"sessionId":"s1"}`))
	id.Machine = "box"
	return spec.FactNote{ID: id, Path: "projects/acme/s1.jsonl", To: size, Facts: f}
}

// A request waits behind no more than one short job of the history's
// intake: while a long transcript's first read is taken in, the writes the
// CLI and the hooks make go through in a few milliseconds each, and the put
// still writes every row.
//
// What it costs when this fails: on a machine with a long history the
// Engine answers no command for minutes, every skein agent send and stop times
// out, and the hooks' events are dropped.
func TestARequestWaitsBehindOneShortJobOfTheIntakeAtMost(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	const calls = 6_000
	put := make(chan error, 1)
	began := time.Now()
	go func() {
		_, err := w.PutFacts(context.Background(), "acme", []spec.FactNote{longNote(calls)}, nil)
		put <- err
	}()
	tick := time.NewTicker(2 * time.Millisecond) // a request every tick, as a busy fleet's CLI and hooks send them
	defer tick.Stop()
	for w.commits.Load() == 0 { // the put is being written
		<-tick.C
	}
	var waits []time.Duration
	var putErr error
	for done := false; !done; {
		select {
		case putErr = <-put:
			done = true
			continue
		default:
		}
		asked := time.Now()
		if err := w.queue(t.Context(), func(context.Context, *sql.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
		waits = append(waits, time.Since(asked))
		<-tick.C
	}
	took := time.Since(began)
	if putErr != nil {
		t.Fatal(putErr)
	}
	slices.Sort(waits)
	p99 := waits[len(waits)*99/100]
	t.Logf("%d requests while the put of %d calls ran %v: p50 %v, p99 %v, longest %v", len(waits), calls, took.Round(time.Millisecond),
		waits[len(waits)/2], p99, waits[len(waits)-1])
	if len(waits) < 10 {
		t.Errorf("%d requests went through while the put ran %v: each waited for the whole put", len(waits), took)
	}
	// the hook's own budget: a request behind the intake answers within it
	if p99 > 300*time.Millisecond {
		t.Errorf("a request waited %v (p99) behind the intake, want under 300ms", p99)
	}
	var n int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM api_calls`).Scan(&n); err != nil || n != calls {
		t.Errorf("the put wrote %d calls (%v), want %d", n, err, calls)
	}
}

// A note's facts are a few statements a table, not one a fact: a table's
// rows go up to batchRows a statement, and a key met twice goes in a later
// one, so the row ends as the facts one at a time made it.
//
// What it costs when this fails: DuckDB parses, binds and plans each fact
// as its own query, and a long history holds the writer for minutes.
func TestANotesFactsAreAFewStatementsATable(t *testing.T) {
	t.Parallel()
	const calls = 1_000
	ss, err := factStmts(longNote(calls).Facts, 1, "box")
	if err != nil {
		t.Fatal(err)
	}
	// a session, its stub batch, calls, tool calls: each table's rows in ceil(1000/256) statements
	if want := 2 + 1 + 2*((calls+batchRows-1)/batchRows) + 2; len(ss) > want {
		t.Errorf("%d facts are %d statements, want at most %d", 2*calls, len(ss), want)
	}
	// a call read twice, its output grown: the second is a later statement, and the row keeps the larger
	w := openChained(t)
	n := longNote(3)
	again := n.Facts.Calls[1]
	again.Out = 900
	n.Facts.Calls = append(n.Facts.Calls, again)
	if _, err := w.PutFacts(t.Context(), "acme", []spec.FactNote{n}, nil); err != nil {
		t.Fatal(err)
	}
	var out int64
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT tokens_out FROM api_calls WHERE id = 'c1'`).Scan(&out); err != nil || out != 900 {
		t.Errorf("a call put twice in one note keeps %d output tokens (%v), want 900", out, err)
	}
}
