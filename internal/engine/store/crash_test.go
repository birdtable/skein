//go:build cgo

package store

// A Writer killed in the middle of its work, and the database opened again
// after it: what committed is there, and nothing of a transaction that had
// not. The child is this test binary, killed by killAt at the point it
// prints.
//
// A kill tests a process crash, not power loss. The system's cache outlives
// a killed process, so what the database wrote and never synced reaches the
// disk all the same: a missing fsync is not caught here.

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// killMarker is the line the child prints at the point it is killed.
const killMarker = "killed here:"

// openRows is how many rows the transaction the child is killed in holds.
const openRows = 200_000

// committedFacts are the facts the child commits before it is killed.
func committedFacts() []spec.Fact {
	at := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	return []spec.Fact{
		{Entity: "builder-2", Field: "state", Value: "running", Source: "a", At: at},
		{Entity: "builder-2", Field: "seen", Value: "06:00", Source: "a", At: at},
		{Entity: "hub", Field: "state", Value: "parked", Source: "a", At: at},
	}
}

// killHere prints killMarker and step on the child's own output, which
// killAt reads, as the line it kills the child at.
func killHere(t *testing.T, step string) {
	t.Helper()
	if _, err := os.Stdout.WriteString(killMarker + " " + step + "\n"); err != nil { //nolint:forbidigo // the child's own output, which killAt reads
		t.Fatal(err)
	}
}

// TestTheHelperRunsOnlyWhenRerun is the child killAt reruns, and passes at
// once in any other run. Given a step and a database's path, it opens a
// Writer there, commits committedFacts with cursor "3", and then, as the
// step says, prints killMarker at once (after-commit), or inside a write
// that has put openRows facts of source b and b's cursor and not committed
// (in-a-write), or inside a backup beside the database, part of its file
// written (in-a-backup). Then it waits to be killed. The steps after-a-hand
// and engine-owns take a state folder instead (handAndWait, ownAndWait).
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) {
	t.Parallel()
	args, ok := testkit.Helper()
	if !ok {
		return
	}
	if len(args) != 2 {
		t.Fatalf("the child was given %q, want a step and a path", args)
	}
	ctx := t.Context()
	switch args[0] {
	case "after-a-hand":
		handAndWait(t, args[1])
	case "engine-owns":
		ownAndWait(t, args[1])
	}
	w, err := OpenWriter(ctx, args[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Put(ctx, committedFacts(), "a", "3"); err != nil {
		t.Fatal(err)
	}
	switch args[0] {
	case "after-commit":
		killHere(t, args[0])
	case "in-a-write":
		err = w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `INSERT INTO facts (entity, field, value, source, read_at)
				SELECT 'agent-' || (i % 50), 'seen', i::VARCHAR, 'b', TIMESTAMP '2026-12-07 06:00:00' + to_microseconds(i)
				FROM range(?) t(i)`, openRows); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO cursors (source, cursor) VALUES ('b', 'end')`); err != nil {
				return err
			}
			killHere(t, args[0])
			<-ctx.Done()
			return ctx.Err()
		})
		t.Fatalf("the write the child is killed in returned: %v", err)
	case "in-a-backup":
		w.reading = func(r io.Reader) io.Reader { return &stopInside{t: t, r: r} }
		err = w.Backup(ctx, backupBeside(args[1]))
		t.Fatalf("the backup the child is killed in returned: %v", err)
	default:
		t.Fatalf("no step %q", args[0])
	}
	<-ctx.Done()
}

// A Writer killed after its commit, or in the middle of a transaction of
// openRows rows, leaves a database that opens again: the facts and cursor
// it committed are there, nothing of the open transaction is, and it takes
// a new write.
//
// What it costs when this fails: a crash of the Engine loses what its
// writer had committed, or leaves half a round in the record, or a file
// that does not open.
func TestAKilledWriterKeepsWhatCommittedAndNothingOfItsOpenWrite(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"after-commit", "in-a-write"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(isolate.TempDir(t), "record.duckdb")
			killAt(t, killMarker, step, path)

			w, err := OpenWriter(t.Context(), path)
			if err != nil {
				t.Fatalf("the database the killed writer left does not open: %v", err)
			}
			defer func() {
				if err := w.Close(); err != nil {
					t.Error(err)
				}
			}()
			for source, want := range map[string]int{"a": len(committedFacts()), "b": 0} {
				var n int
				if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM facts WHERE source = ?`, source).Scan(&n); err != nil || n != want {
					t.Errorf("source %s: %d facts (%v), want %d", source, n, err, want)
				}
			}
			var cursors string
			if err := w.s.db.QueryRowContext(t.Context(),
				`SELECT coalesce(string_agg(source || '=' || cursor, ' ' ORDER BY source), '') FROM cursors`).Scan(&cursors); err != nil || cursors != "a=3" {
				t.Errorf("the cursors are %q (%v), want only a=3", cursors, err)
			}
			if err := w.Put(t.Context(), []spec.Fact{{Entity: "hub", Field: "state", Value: "running", Source: "c",
				At: time.Date(2026, 12, 7, 7, 0, 0, 0, time.UTC)}}, "c", "1"); err != nil {
				t.Errorf("the database the killed writer left takes no new write: %v", err)
			}
		})
	}
}

// handAndWait is the after-a-hand child: it hands two fleets to the machine
// database of the state folder, one of them twice with another environment,
// and takes the other back, then prints killMarker and waits to be killed.
func handAndWait(t *testing.T, state string) {
	t.Helper()
	ctx := t.Context()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: state})
	if err != nil {
		t.Fatal(err)
	}
	list := w.FleetList()
	roster := filepath.Join(state, "skein.toml")
	for _, f := range []spec.Fleet{
		{Name: "acme", File: roster, Env: map[string]string{"ACME": "1"}},
		{Name: "tidy", File: roster},
		{Name: "acme", File: roster, Env: map[string]string{"ACME": "2"}},
	} {
		if _, err := list.Hand(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := list.Take(ctx, "tidy"); err != nil {
		t.Fatal(err)
	}
	killHere(t, "after-a-hand")
	<-ctx.Done()
}

// An Engine killed after it listed its fleets leaves the list as it last
// wrote it, so the next one owns the same fleets.
//
// What it costs when this fails: after a crash nothing restarts a fleet's
// agents until a person hands it over again.
func TestAKilledEngineKeepsTheFleetsItListed(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	killAt(t, killMarker, "after-a-hand", state)

	w, err := OpenMachineWriter(t.Context(), paths.Dirs{State: state})
	if err != nil {
		t.Fatalf("the machine's database the killed engine left does not open: %v", err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	got, err := w.FleetList().Read(t.Context())
	if err != nil || len(got) != 1 || got[0].Name != "acme" || got[0].Env["ACME"] != "2" {
		t.Errorf("the list after the kill is %v (%v), want acme alone with its second environment", got, err)
	}
}
