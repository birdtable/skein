package index

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// another is an index of skein's at version ver, as another skein left it
// at name in dir: one session's facts, its log written into the file.
func another(t *testing.T, dir, name string, ver int) string {
	t.Helper()
	return stamped(t, copyIndex(t, filledFile(t), dir, name), ver)
}

// filledFile is filled's index file, closed, its log in the file: one a
// test builds once and copies to each index it needs.
func filledFile(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	filled(t, src)
	return filepath.Join(src, File)
}

// stamped sets the index file at path to version ver, as a skein of that
// version left it, and checkpoints its log into the file.
func stamped(t *testing.T, path string, ver int) string {
	t.Helper()
	db := sql.OpenDB(connector{dsn: uri(path) + "?" + plainDSN})
	defer func() { _ = db.Close() }()
	for _, s := range []string{fmt.Sprintf("PRAGMA user_version = %d", ver), "PRAGMA wal_checkpoint(TRUNCATE)"} {
		if _, err := db.ExecContext(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// untouched fails when the file at path is no longer the bytes it held.
func untouched(t *testing.T, path string, was []byte) {
	t.Helper()
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, was) {
		t.Errorf("%s was touched: %v", filepath.Base(path), err)
	}
}

// A skein of a newer minor run on a machine whose installed skein
// keeps an older one's index makes its own, a copy of the older upgraded
// to this schema, and never writes the older's file: the release goes on
// reading its index, and the counts of transcripts Claude swept since
// carry over. Of two older minors of this major, the newer is the
// copy's source. The first case is this machine's on 31 Oct: the shared
// index.db at the release's schema, and a build of a newer one.
//
// What it costs when this fails: a dev build run once on the machine's
// state migrates the shared index, and the installed release refuses it
// and reads every transcript whole until the versions match.
func TestABuildBesideAnOlderSkeinKeepsItsOwnIndex(t *testing.T) {
	t.Parallel()
	stmts := twoZero(t)
	want := schemaOf(t, raw(t, func() string { d := t.TempDir(); open(t, d).Close(); return d }()))
	// the shared index at the release's schema, built once; each case
	// copies it
	base := filepath.Join(t.TempDir(), Shared)
	twoZeroAt(t, base, append(slices.Clone(stmts), "SELECT 1"))
	built(t, base)
	t.Run("the shared index alone", func(t *testing.T) {
		dir := t.TempDir()
		shared := copyIndex(t, base, dir, Shared)
		kept(t, dir, want, 1, shared)
	})
	t.Run("the newer of two older minors", func(t *testing.T) {
		if Minor < 1 {
			t.Skip("no older minor of this major")
		}
		dir := t.TempDir()
		shared := copyIndex(t, base, dir, Shared)
		newer := another(t, dir, fmt.Sprintf("index-%d.%d.db", Major, Minor-1), schemaVersion-1)
		kept(t, dir, want, filledCalls, shared, newer)
	})
}

// kept opens this skein's index in dir, and checks it is a copy holding
// calls calls, at this schema, which a round writes, and every file of
// others is as it was.
func kept(t *testing.T, dir, want string, calls int, others ...string) {
	t.Helper()
	was := map[string][]byte{}
	for _, o := range others {
		was[o], _ = os.ReadFile(o)
	}
	x := open(t, dir)
	if _, err := x.Round(ctx, Budget{}, func(Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if s, err := x.Read().Sessions(ctx, SessionQuery{}); err != nil || len(s) != 1 {
		t.Errorf("this skein's index: %v, %v", s, err)
	}
	db := raw(t, dir)
	if n := count(t, db, "SELECT count(*) FROM calls"); n != calls {
		t.Errorf("this skein's index holds %d calls, want %d", n, calls)
	}
	if n := count(t, db, "PRAGMA user_version"); n != schemaVersion || schemaOf(t, db) != want {
		t.Errorf("this skein's index is at %d, its schema a new one's: %v", n, schemaOf(t, db) == want)
	}
	x.Close()
	if fi, err := os.Stat(filepath.Join(dir, File)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("this skein's index: %v, %v", fi, err)
	}
	for _, o := range others {
		untouched(t, o, was[o])
	}
	if got := asides(t, dir); len(got) != 0 {
		t.Errorf("set aside: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "lock")); err == nil {
		t.Error("this skein took the older skeins' lock file")
	}
}

// An older major's index, and a newer one's, are not copied: this
// skein makes its own new and leaves both as they are, and refuses
// neither.
//
// What it costs when this fails: an older major's rows are read as this
// schema's, or a newer skein's index stops this one opening its own.
func TestAnotherMajorsIndexIsLeftAndThisOneMadeNew(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// one index of skein's, built once, copied and set to each major
	src := filledFile(t)
	built(t, src)
	older := stamped(t, copyIndex(t, src, dir, Shared), (Major-1)*1000)
	newer := stamped(t, copyIndex(t, src, dir, fmt.Sprintf("index-%d.0.db", Major+1)), (Major+1)*1000)
	olderWas, _ := os.ReadFile(older)
	newerWas, _ := os.ReadFile(newer)
	x := open(t, dir)
	if s, err := x.Read().Sessions(ctx, SessionQuery{}); err != nil || len(s) != 0 {
		t.Errorf("this skein's index: %v, %v", s, err)
	}
	x.Close()
	untouched(t, older, olderWas)
	untouched(t, newer, newerWas)
}

// The copy is made while the older skein writes its index on.
// It is one snapshot, every row a commit made whole, and it never holds
// the writer: a copy reads, and in WAL mode a reader blocks no writer.
//
// The writer waits for no lock at all (busy_timeout 0), so a copy that
// held one fails its next write at once, at any load, and no clock
// decides it (a write timed against 250 ms failed on a loaded
// box). The copy starts once the writer has written and ends while it
// still writes, so writes land while it runs. The writer checkpoints its
// log into the file after every commit (wal_autocheckpoint 1), so a few
// hundred rows move the file under the copy as 30,000 did, and a copy
// that reads the file and its log as bytes is torn.
//
// What it costs when this fails: the release's round fails busy while a
// build beside it starts, or the build's index holds half a commit.
func TestTheCopyIsOneSnapshotAndNeverHoldsTheWriter(t *testing.T) {
	// Serial: its writer has busy_timeout 0, and under parallel tests at load 12 it met a busy once.
	// A copy is an attempt: on a loaded box the writer may not be scheduled
	// while open copies, and a copy no write overlapped proves nothing of
	// the writer, so a fresh one is made, up to copyAttempts.
	const copyAttempts = 5
	var c copied
	for a := 1; a <= copyAttempts; a++ {
		if c = copyBesideAWriter(t); c.to != c.from {
			t.Logf("attempt %d of %d: a write landed while the copy was made", a, copyAttempts)
			break
		}
		if a == copyAttempts {
			t.Fatalf("no write landed while the copy was made, in %d attempts, so it proves nothing of the writer", copyAttempts)
		}
	}
	db := raw(t, c.dir)
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Errorf("the copy: %q, %v", check, err)
	}
	rows, top := count(t, db, "SELECT count(*) FROM pad"), count(t, db, "SELECT max(n) FROM pad")
	t.Logf("the copy holds %d rows; the writer wrote %d, %d of them while the copy was made", rows, c.last, c.to-c.from)
	if rows != top || rows%2 != 0 || int64(rows) < c.from || int64(rows) > c.last {
		t.Errorf("the copy holds %d rows up to %d, of %d written, %d before it began: not one snapshot of whole commits", rows, top, c.last, c.from)
	}
}

// copied is one copy made beside a writer: the folder it was made in, and
// the rows written before it began, when it ended, and in all.
type copied struct {
	dir            string
	from, to, last int64
}

// copyBesideAWriter is one attempt of TestTheCopyIsOneSnapshotAndNeverHoldsTheWriter:
// an older skein's index in a folder of its own, its writer writing on,
// and this skein's open copying it. A write that fails fails the test.
func copyBesideAWriter(t *testing.T) copied {
	t.Helper()
	const before = 400
	dir := t.TempDir()
	shared := another(t, dir, Shared, schemaVersion-1)
	w := sql.OpenDB(connector{dsn: uri(shared) + "?" + strings.Replace(writeDSN, wait, "_pragma=busy_timeout(0)&_pragma=wal_autocheckpoint(1)", 1)})
	defer func() { _ = w.Close() }()
	w.SetMaxOpenConns(1)
	pad := bytes.Repeat([]byte{1}, 8192)
	for _, s := range []string{"CREATE TABLE pad (n INTEGER PRIMARY KEY, b BLOB)",
		fmt.Sprintf("WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM r WHERE n < %d) INSERT INTO pad SELECT n, ? FROM r", before)} {
		if _, err := w.ExecContext(ctx, s, pad); err != nil {
			t.Fatal(err)
		}
	}
	var n atomic.Int64
	n.Store(before)
	// the writer writes until stopped, or until a write fails: then ended
	// closes with failed set, and nothing waits on a write to come
	var failed error
	stop, ended, wrote := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for k := 0; ; k++ {
			select {
			case <-stop:
				return
			default:
			}
			// two rows a commit: a copy that holds one without the other is torn
			at := n.Load()
			if _, err := w.ExecContext(ctx, "INSERT INTO pad VALUES (?, ?), (?, ?)", at+1, pad, at+2, pad); err != nil {
				failed = err
				return
			}
			n.Add(2)
			if k == 10 {
				close(wrote)
			}
		}
	}()
	select {
	case <-wrote:
	case <-ended:
	}
	from := n.Load()
	x := open(t, dir)
	to := n.Load()
	for n.Load() == to { // and the writer writes on past the copy
		select {
		case <-ended:
		default:
			runtime.Gosched()
			continue
		}
		break
	}
	close(stop)
	<-ended
	if failed != nil {
		t.Fatalf("the older skein's write failed while the copy was made: %v", failed)
	}
	x.Close()
	return copied{dir: dir, from: from, to: to, last: n.Load()}
}
