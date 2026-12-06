package index

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/skein/internal/kernel/fact"
)

// asides are the files set aside in dir, by name: not an index a skein
// keeps for its version (#375).
func asides(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, "index-*.db"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range m {
		m[i] = filepath.Base(m[i])
	}
	return slices.DeleteFunc(m, versioned.MatchString)
}

// filledCalls is how many calls filled's session holds: enough rows to
// count in a copy, which is all its tests read (#1364; it was 200).
const filledCalls = 20

// filled is an index in dir holding one session's facts.
func filled(t *testing.T, dir string) {
	t.Helper()
	x, err := Open(ctx, dir, opts())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 300)))
	advance(t, x, id, path, Position{}, 300, []byte("s"), session("s1", filledCalls, t0))
	x.Close()
}

// D8 rule 7, and #273's proof: a file cut short, a file that isn't skein's
// and #267's index of another version are each set aside, kept, and the
// index made again; an older major is copied aside and rebuilt in place,
// and the copy reads, holding the calls the rebuilt index does not (D7,
// Versions).
//
// What it costs when this fails: skein opens a file it can't read and
// every reader falls back to raw parses for good, or it deletes a file a
// person might want.
func TestATruncatedAForeignAndAnOldFileAreSetAsideAndRebuilt(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		make  func(t *testing.T, dir string)
		tag   string
		calls int // the copy set aside holds, where it is an index of skein's
	}{
		"truncated": {func(t *testing.T, dir string) {
			filled(t, dir)
			p := filepath.Join(dir, File)
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(p, fi.Size()/2); err != nil {
				t.Fatal(err)
			}
		}, "corrupt", 0},
		"not a database": {func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, File), []byte(strings.Repeat("not sqlite\n", 50)), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "foreign", 0},
		"another program's database": {func(t *testing.T, dir string) {
			db := raw(t, dir)
			if _, err := db.ExecContext(ctx, "CREATE TABLE notes (body TEXT)"); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
		}, "foreign", 0},
		"#267's index": {func(t *testing.T, dir string) {
			db := raw(t, dir)
			for _, s := range []string{"PRAGMA journal_mode = WAL",
				"CREATE TABLE transcripts (dev INTEGER, ino INTEGER, path TEXT, state BLOB, PRIMARY KEY (dev, ino))",
				"INSERT INTO transcripts VALUES (1, 2, '/x', x'00')", "PRAGMA user_version = 1"} {
				if _, err := db.ExecContext(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			_ = db.Close()
		}, "old", 0},
		"an older major's index": {func(t *testing.T, dir string) {
			filled(t, dir)
			db := raw(t, dir)
			if _, err := db.ExecContext(ctx, "PRAGMA user_version = 1000"); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
		}, "old", filledCalls},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			c.make(t, dir)
			setAside(t, dir, c.tag, c.calls)
		})
	}
}

// setAside opens the index in dir, and checks the file there was set
// aside once under tag, the index made again in place only where it was
// skein's own, and a copy of skein's holds calls calls the rebuilt index
// does not.
func setAside(t *testing.T, dir, tag string, calls int) {
	t.Helper()
	before, _ := os.Stat(filepath.Join(dir, File))
	x := open(t, dir)
	if _, err := x.Read().Sessions(ctx, SessionQuery{}); err != nil {
		t.Fatalf("the index made again does not read: %v", err)
	}
	got := asides(t, dir)
	if len(got) != 1 || !strings.HasPrefix(got[0], "index-"+tag+"-") {
		t.Errorf("set aside: %v, want one index-%s-*", got, tag)
	}
	after, _ := os.Stat(filepath.Join(dir, File))
	if inPlace := os.SameFile(before, after); inPlace != (tag == "old") {
		t.Errorf("rebuilt in place: %v", inPlace)
	}
	var auto int
	if err := raw(t, dir).QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&auto); err != nil || auto != 2 {
		t.Errorf("auto_vacuum %d, %v; want 2, incremental", auto, err)
	}
	if calls == 0 || len(got) != 1 {
		return
	}
	old := sql.OpenDB(connector{dsn: uri(filepath.Join(dir, got[0])) + "?" + plainDSN + "&_query_only=1"})
	defer func() { _ = old.Close() }()
	if n := count(t, old, "SELECT count(*) FROM calls"); n != calls {
		t.Errorf("the copy holds %d calls, want %d", n, calls)
	}
	if n := count(t, raw(t, dir), "SELECT count(*) FROM calls"); n != 0 {
		t.Errorf("the rebuilt index holds %d calls", n)
	}
}

// D8 rule 7: an index newer than this skein is left as it is: an old
// binary must never move a newer file aside.
func TestANewerIndexIsLeftAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	filled(t, dir)
	db := raw(t, dir)
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = 3000"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	b, _ := os.ReadFile(filepath.Join(dir, File))
	if _, err := Open(ctx, dir, opts()); !errors.Is(err, ErrSchema) {
		t.Fatalf("opening a newer index: %v", err)
	}
	a, _ := os.ReadFile(filepath.Join(dir, File))
	if !bytes.Equal(a, b) || len(asides(t, dir)) != 0 {
		t.Error("a newer index was touched")
	}
}

// D8 rule 7: a fresh file never has a stale log replayed into it.
func TestAStaleLogBesideAFreshFileIsNotReplayed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	filled(t, dir)
	if err := os.Remove(filepath.Join(dir, File)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, File+"-wal"), bytes.Repeat([]byte{7}, 8192), 0o600); err != nil {
		t.Fatal(err)
	}
	x := open(t, dir)
	if s, err := x.Read().Sessions(ctx, SessionQuery{}); err != nil || len(s) != 0 {
		t.Errorf("a fresh index: %v, %v", s, err)
	}
}

// D8 rule 7: a process holding the index open reads on through a rebuild,
// which keeps the inode; and the log is bounded after it.
//
// What it costs when this fails: the view, open all day, writes to a file
// nobody reads, or stops answering after doctor --rebuild-index.
func TestALiveHandleSurvivesARebuildAndTheLogIsBounded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	filled(t, dir)
	viewer := open(t, dir)
	if s, err := viewer.Read().Sessions(ctx, SessionQuery{}); err != nil || len(s) != 1 {
		t.Fatalf("before: %v, %v", s, err)
	}
	doctor := open(t, dir)
	if err := doctor.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := viewer.Read().Sessions(ctx, SessionQuery{})
	if err != nil || len(s) != 0 {
		t.Errorf("after: %v, %v", s, err)
	}
	if fi, err := os.Stat(filepath.Join(dir, File+"-wal")); err == nil && fi.Size() > 1<<20 {
		t.Errorf("the log is %d bytes after a rebuild", fi.Size())
	}
	if len(asides(t, dir)) != 1 {
		t.Errorf("no copy kept: %v", asides(t, dir))
	}
}

// D8 rule 8: a lock file unlinked while it was held locks nothing, so it is
// opened again and taken.
func TestAnUnlinkedLockFileIsTakenAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	if err := os.Remove(filepath.Join(dir, Lock)); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Round(ctx, Budget{}, func(Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, Lock)); err != nil {
		t.Errorf("the lock file was not made again: %v", err)
	}
}

// D8 rule 15: the test's own folder, on this machine's disk, is local.
func TestARemoteFileSystemIsRefused(t *testing.T) {
	t.Parallel()
	if disk, err := local(t.TempDir(), appdirs.Volume); err != nil || disk != diskLocal {
		t.Fatalf("the test's own folder: %q, %v; want local", disk, err)
	}
	// each refusal's reading is TestOnlyANetworkOrFuseVolumeIsRefusedAndAnUnknownOneOpensAsUnknown's
}

// D8 rule 4: a database another writer holds without the lock fails a
// round by SQLite's own busy refusal, after the connection's 250 ms wait,
// never by waiting out the round's budget. The refusal is what is held, not
// the clock: the writer's busy_timeout is read back as 250, the round fails
// ErrLocked, counted Busy and never Deadline, under a budget it would have
// to wait 30 s to reach. The one bound, 4 s, is a ceiling below the driver's
// 5 s default, never a timing: it measured 848 ms at load 41 (drain 4b).
//
// What it costs when this fails: a command's two-second budget becomes the
// driver's five-second wait, measured at five to seven.
func TestABusyDatabaseFailsARoundAtOnce(t *testing.T) {
	// Not parallel: a rogue writer holds the database for the whole test.
	dir := t.TempDir()
	x := open(t, dir)
	rogue := raw(t, dir)
	c, err := rogue.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = c.ExecContext(ctx, "ROLLBACK") }()
	start := time.Now()
	_, err = x.Round(ctx, Budget{Time: 30 * time.Second}, func(Tx) error { return nil })
	took := time.Since(start)
	if !errors.Is(err, ErrLocked) {
		t.Errorf("a round against a busy database: %v, want SQLite's busy refusal as ErrLocked", err)
	}
	if h := x.Health(); h.Busy != 1 || h.Deadline != 0 {
		t.Errorf("health: %+v, want one busy round and no deadline", h)
	}
	if took > 4*time.Second {
		t.Errorf("it waited %v: past the 250 ms busy wait and toward the driver's 5 s default", took)
	}
	w, err := x.writer()
	if err != nil {
		t.Fatal(err)
	}
	var wait int
	if err := w.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&wait); err != nil || wait != 250 {
		t.Errorf("the writer's busy_timeout: %d %v, want 250", wait, err)
	}
}

// schemaOf is every table, index and view in db, as SQLite holds them:
// not the planner's statistics, which PRAGMA optimize writes as it likes.
func schemaOf(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT type, name, sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite_stat%' ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var b strings.Builder
	for rows.Next() {
		var typ, name, s string
		if err := rows.Scan(&typ, &name, &s); err != nil {
			t.Fatal(err)
		}
		b.WriteString(typ + " " + name + "\n" + s + "\n")
	}
	return b.String()
}

// twoZero is 2.0's schema as its golden file held it, tables first: the
// file lists its statements by type, then name.
func twoZero(t *testing.T) []string {
	t.Helper()
	ddl, err := os.ReadFile(filepath.Join("testdata", "schema-2.0.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var stmts []string
	for _, kind := range []string{"PRAGMA", "CREATE TABLE", "CREATE INDEX", "CREATE UNIQUE INDEX", "CREATE VIEW"} {
		for _, s := range strings.Split(string(ddl), ";\n") {
			if strings.HasPrefix(strings.TrimSpace(s), kind) {
				stmts = append(stmts, s)
			}
		}
	}
	return stmts
}

// #353: a new index made after the first in a process replays the schema
// the first left, and holds what one made from 2.0 and the minors holds,
// statement for statement.
//
// What it costs when this fails: an index made second in a process, the
// view's after a rebuild, has a schema no upgrade gives, and a later minor
// meets a table it does not expect.
func TestASchemaMadeAgainIsTheSchemaMadeWhole(t *testing.T) {
	// Not parallel: it empties the schema every Open replays, and an index
	// another test made between that and its first make would be a replay,
	// so the two it compares would both be. Serial tests end before a
	// parallel one starts.
	made.mu.Lock()
	was := made.stmts
	made.stmts = nil
	made.mu.Unlock()
	t.Cleanup(func() { made.set(was) })
	whole, again := t.TempDir(), t.TempDir()
	open(t, whole).Close()
	if _, ok := made.get(); !ok {
		t.Fatal("the first make kept no schema to replay")
	}
	open(t, again).Close()
	if a, b := schemaOf(t, raw(t, whole)), schemaOf(t, raw(t, again)); a != b {
		t.Errorf("a schema made again differs from one made whole:\n%s\n---\n%s", b, a)
	}
}

// #298: a 2.0 index, made from 2.0's schema as #273 wrote it, opens as
// this skein's minor in place: the same file, every row it held, and the
// schema a new index has, applied whole even where a part of 2.1 is there
// already.
//
// What it costs when this fails: every machine's index is set aside and
// built again on upgrade, or a 2.0 file fails to open and the view reads
// every transcript raw.
func TestATwoZeroIndexIsUpgradedInPlace(t *testing.T) {
	t.Parallel()
	stmts := twoZero(t)
	starts := ""
	for _, d := range minors[1] {
		if strings.Contains(d.sql, "CREATE TABLE IF NOT EXISTS starts") {
			starts = d.sql
		}
	}
	fresh := t.TempDir()
	open(t, fresh)
	want := schemaOf(t, raw(t, fresh))
	// one 2.0 file, built once; each case upgrades its own copy
	base := filepath.Join(t.TempDir(), "2.0.db")
	twoZeroAt(t, base, stmts)
	built(t, base)
	for name, part := range map[string]string{"2.0": "SELECT 1", "2.0 and part of 2.1": starts} {
		t.Run(name, func(t *testing.T) { upgraded(t, base, part, want) })
	}
}

// upgraded copies the 2.0 file base, holding a message, applies part to
// the copy, opens it, and checks it is this skein's minor in place with
// schema want.
func upgraded(t *testing.T, base, part, want string) {
	t.Helper()
	dir := t.TempDir()
	copied := copyIndex(t, base, dir, File)
	w := sql.OpenDB(connector{dsn: uri(copied) + "?" + plainDSN})
	for _, s := range []string{part, "PRAGMA wal_checkpoint(TRUNCATE)"} {
		if _, err := w.ExecContext(ctx, s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
	_ = w.Close()
	before, err := os.Stat(copied)
	if err != nil {
		t.Fatal(err)
	}
	x := open(t, dir)
	if after, err := os.Stat(filepath.Join(dir, File)); err != nil || !os.SameFile(before, after) || len(asides(t, dir)) != 0 {
		t.Errorf("the 2.0 file was replaced: %v, asides %v", err, asides(t, dir))
	}
	db := raw(t, dir)
	if got := schemaOf(t, db); got != want {
		t.Errorf("an upgraded 2.0 index's schema is not a new one's:\n%s\nwant\n%s", got, want)
	}
	var v string
	if err := db.QueryRowContext(ctx, stMetaGet, sql.Named("key", metaSchema)).Scan(&v); err != nil || v != fmt.Sprintf("%d.%d", Major, Minor) {
		t.Errorf("meta schema %q, %v", v, err)
	}
	// a 2.1 fact on what was 2.0's message
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 10)))
	advance(t, x, id, path, Position{}, 10, nil, fact.Facts{Messages: []fact.Message{{Action: "a1", MsgID: "m1", OK: yes()}}})
	for q, n := range map[string]int{
		"PRAGMA user_version": schemaVersion,
		"SELECT count(*) FROM messages WHERE action_id = 'a1' AND msg_id = 'm1' AND ok = 1 AND bytes = 12": 1,
	} {
		if got := count(t, db, q); got != n {
			t.Errorf("%s: %d, want %d", q, got, n)
		}
	}
}

// twoZeroAt makes a 2.0 index of stmts at path, holding one session's
// call and its message.
func twoZeroAt(t *testing.T, path string, stmts []string) {
	t.Helper()
	db := sql.OpenDB(connector{dsn: uri(path) + "?" + plainDSN})
	defer func() { _ = db.Close() }()
	for _, s := range append(stmts,
		`INSERT INTO sources (id, machine, kind, dev, ino, head_len, head_sum, path, first_read_at, last_read_at)
		 VALUES (1, 'box', 'transcript', 1, 2, 0, x'', '/s.jsonl', 1761051600000, 1761051600000)`,
		`INSERT INTO sessions (id, machine, kind, source_id, started_at) VALUES ('s1', 'box', 'main', 1, 1761051600000)`,
		`INSERT INTO calls (id, session_id, seq, at, model, source_id, at_offset) VALUES ('c1', 's1', 0, 1761051600000, 'claude-x', 1, 0)`,
		`INSERT INTO actions (id, call_id, session_id, at, tool, source_id, at_offset) VALUES ('a1', 'c1', 's1', 1761051600000, 'SendMessage', 1, 0)`,
		`INSERT INTO messages (action_id, bytes) VALUES ('a1', 12)`,
		"PRAGMA wal_checkpoint(TRUNCATE)") {
		if _, err := db.ExecContext(ctx, s); err != nil {
			t.Fatalf("%.60s: %v", s, err)
		}
	}
}
