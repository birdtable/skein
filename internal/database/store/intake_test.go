//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"runtime"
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
// intake. Whatever holds the writer, a job of the intake or another request,
// a request queued meanwhile runs before the intake's next job; and a long
// transcript's first read is many such jobs, each a statement of at most
// batchRows rows, never one. The test judges the order and the cut, and no
// time: how long a job takes is the machine's.
//
// What it costs when this fails: on a machine with a long history the
// Engine answers no command for minutes, every skein agent send and stop times
// out, and the hooks' events are dropped.
func TestARequestWaitsBehindOneShortJobOfTheIntakeAtMost(t *testing.T) {
	t.Parallel()
	w := openChained(t)
	// a writer that took either queue as it came would pass one round by
	// chance, and not all of them
	for round := range 40 {
		if got := orderBehind(t, w, round%2 == 0); !slices.Equal(got, []string{"holder", "request", "intake"}) {
			t.Fatalf("round %d ran %q, want the request before the intake's next job", round, got)
		}
	}

	const calls = 6_000
	n := longNote(calls)
	ss, err := factStmts(n.Facts, 1, "box")
	if err != nil {
		t.Fatal(err)
	}
	before := w.commits.Load()
	if _, err := w.PutFacts(t.Context(), "acme", []spec.FactNote{n}, nil); err != nil {
		t.Fatal(err)
	}
	// the source's own job, then one a statement, the last with the file's move
	jobs := w.commits.Load() - before
	if want := int64(1 + len(ss)); jobs != want {
		t.Errorf("the put of %d statements was %d jobs, want %d", len(ss), jobs, want)
	}
	if least := int64(2 * calls / 128); jobs < least { // a row a call and one a tool call, 128 a statement
		t.Errorf("the put of %d calls was %d jobs, want at least %d: a request waits behind a long one", calls, jobs, least)
	}
	var rows int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM api_calls`).Scan(&rows); err != nil || rows != calls {
		t.Errorf("the put wrote %d calls (%v), want %d", rows, err, calls)
	}
}

// orderBehind is the order w ran three writes in: a holder, which is a job
// of the intake or a request, and a job of the intake and a request that
// were both queued, the intake's first, while the holder ran.
func orderBehind(t *testing.T, w *Writer, intakeHolds bool) []string {
	t.Helper()
	var ran []string // the writer's goroutine alone appends, before it answers each write
	running, release, errs := make(chan struct{}), make(chan struct{}), make(chan error, 3)
	wrote := func(name string) write {
		return func(context.Context, *sql.Tx) error {
			if name == "holder" {
				close(running)
				<-release
			}
			ran = append(ran, name)
			return nil
		}
	}
	hold := w.queue
	if intakeHolds {
		hold = w.queueIntake
	}
	go func() { errs <- hold(t.Context(), wrote("holder")) }()
	<-running
	go func() { errs <- w.queueIntake(t.Context(), wrote("intake")) }()
	for *w.below.state(time.Now()).Waiting == 0 {
		runtime.Gosched()
	}
	go func() { errs <- w.queue(t.Context(), wrote("request")) }()
	for len(w.in) == 0 {
		runtime.Gosched()
	}
	close(release)
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	return ran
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
	// a session, its stub batch, calls, tool calls: each table's rows in ceil(1000/batchRows) statements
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
