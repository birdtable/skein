package index

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// The test binary runs again as a child for the tests that need a second
// process: a kill mid-round, and several writers at once.
func TestMain(m *testing.M) {
	if c := os.Getenv(childEnv); c != "" {
		os.Exit(child(c))
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

var ctx = context.Background()

// t0 is the fixtures' clock: 13:00 UTC on 2026-10-21.
var t0 = time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)

const testFormat = 7

func opts() Options {
	return Options{Machine: "box", Format: testFormat, Now: func() time.Time { return t0 }, ReadTimeout: TestReadTimeout}
}

func open(t *testing.T, dir string) *Index {
	t.Helper()
	x, err := Open(ctx, dir, opts())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Close)
	return x
}

// copyIndex copies the closed index file src to name in dir, and is the
// copy's path, so each case of a test opens its own file of one index the
// test built once. src must be checkpointed into the file whole,
// as wal_checkpoint(TRUNCATE) leaves it and its last close removes the
// log: a -wal beside it fails the test, for a copy without its log is
// torn.
func copyIndex(t *testing.T, src, dir, name string) string {
	t.Helper()
	switch _, err := os.Stat(src + "-wal"); {
	case err == nil:
		t.Fatalf("%s has a log beside it: a copy of the file alone is torn", filepath.Base(src))
	case !errors.Is(err, fs.ErrNotExist):
		t.Fatal(err)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// built checks, once every case of t has run, that the index file src is
// still at the version and the bytes it held when the test built it: a
// case that opened it in place of its copy moved its version, and one that
// wrote it changed its bytes, whatever order the cases ran in.
func built(t *testing.T, src string) {
	t.Helper()
	was, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	ver := version(was)
	t.Cleanup(func() {
		now, err := os.ReadFile(src)
		switch {
		case err != nil:
			t.Errorf("the index the cases copied: %v", err)
		case version(now) != ver:
			t.Errorf("the index the cases copied is at version %d, not the %d it was built at: a case opened it in place of its copy", version(now), ver)
		case !bytes.Equal(now, was):
			t.Errorf("the index the cases copied was written: a case wrote it in place of its copy")
		}
	})
}

// version is the user_version a SQLite file's header holds, at byte 60,
// read without opening it: an open could write it.
func version(b []byte) int {
	if len(b) < 64 {
		return -1
	}
	return int(binary.BigEndian.Uint32(b[60:64]))
}

// file writes b at path and identifies it.
func file(t *testing.T, path string, b []byte) FileID {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return identify(t, path)
}

func identify(t *testing.T, path string) FileID {
	t.Helper()
	f, err := os.Open(path) //nolint:gosec // the test's own
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	id, err := Identify(f, fi)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// advance is one round advancing one file.
func advance(t *testing.T, x *Index, id FileID, path string, from Position, to int64, state []byte, f fact.Facts) Written {
	t.Helper()
	w, err := x.Round(ctx, Budget{}, func(tx Tx) error { return tx.Advance(id, path, from, to, state, f) })
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// resume is Resume, failing the test on an error.
func resume(t *testing.T, x *Index, id FileID) (Position, bool) {
	t.Helper()
	p, ok, err := x.Read().Resume(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return p, ok
}

// raw is a plain connection to the index's file, for what the tests check
// beneath the API.
func raw(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db := sql.OpenDB(connector{dsn: uri(filepath.Join(dir, File)) + "?" + plainDSN})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func yes() *bool         { b := true; return &b }
func no() *bool          { b := false; return &b }
func i64(v int64) *int64 { return &v }

// session is the facts of one main session of n calls, each one tool call,
// a prompt before the first, from at, a second apart, as one file holds
// them: line k at offset 100k.
func session(id string, n int, at time.Time) fact.Facts {
	f := fact.Facts{
		Sessions: []fact.Session{{ID: id, Kind: fact.Main, Project: "/work/acme", Agent: "hub", StartedAt: at}},
		Prompts:  []fact.Prompt{{ID: id + "-p", Session: id, Origin: "human", At: at, Offset: 0}},
	}
	for k := 1; k <= n; k++ {
		c := fmt.Sprintf("%s-c%d", id, k)
		ts := at.Add(time.Duration(k) * time.Second)
		f.Calls = append(f.Calls, fact.Call{ID: c, Session: id, Prompt: id + "-p", Seq: int64(k), At: ts, Model: "claude-x",
			In: 10, Out: int64(k), Thinking: 1, CacheRead: 100 * int64(k), Cache5m: 5, Cache1h: 1, Offset: int64(100 * k)})
		f.Actions = append(f.Actions, fact.Action{ID: c + "-a", Call: c, Session: id, At: ts, Tool: "Read", Target: "go.mod",
			OK: yes(), ResultBytes: i64(40), Offset: int64(100*k + 50)})
	}
	return f
}
