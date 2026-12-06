package index

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-files/lock"
)

// What inspect finds at index.db.
type verdict int

const (
	current verdict = iota // this schema: open it
	fresh                  // missing, or an empty database: make it
	foreign                // not skein's index, or not a database: move it aside, make it
	corrupt                // skein's, damaged or cut short: move it aside, make it
	older                  // an older major: copy it aside, rebuild in place
	minor                  // an older minor of this major: add what is new
)

// The header of a database file, and where in it what inspect reads lives
// (https://www.sqlite.org/fileformat2.html, "The Database Header").
const (
	headerLen     = 100
	magic         = "SQLite format 3\x00"
	offPageSize   = 16
	offChange     = 24
	offPageCount  = 28
	offValidFor   = 92
	offUserVer    = 60
	offAppID      = 68
	s1Version     = 1 // the first index: no application_id, user_version 1
	s1Table       = "transcripts"
	asideStampFmt = "2006-01-02T150405"
)

// inspect is what is at index.db now, read without a lock. A version newer
// than this skein's is ErrSchema: it is never moved, never touched.
func (x *Index) inspect(ctx context.Context) (verdict, error) {
	f, err := os.Open(x.path())
	if errors.Is(err, os.ErrNotExist) {
		return fresh, nil
	}
	if err != nil {
		return 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return 0, err
	}
	h := make([]byte, headerLen)
	n, err := io.ReadFull(f, h)
	_ = f.Close()
	switch {
	case fi.Size() == 0:
		return fresh, nil
	case err != nil && n < headerLen, string(h[:len(magic)]) != magic:
		return foreign, nil
	case short(h, fi.Size(), x.path()):
		return corrupt, nil
	}
	db := sql.OpenDB(connector{dsn: x.dsn(plainDSN + "&_query_only=1")})
	defer func() { _ = db.Close() }()
	var app, ver, tables int64
	var s1 int
	err = db.QueryRowContext(ctx, `SELECT (SELECT application_id FROM pragma_application_id), (SELECT user_version FROM pragma_user_version),
		(SELECT count(*) FROM sqlite_master), (SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?)`, s1Table).
		Scan(&app, &ver, &tables, &s1)
	if err != nil {
		if errors.Is(classify(err), ErrCorrupt) {
			return corrupt, nil
		}
		return 0, classify(err)
	}
	switch {
	case app == applicationID && ver == schemaVersion:
		return current, nil
	case app == applicationID && ver > schemaVersion:
		return 0, fmt.Errorf("%w: the index is version %d.%d, newer than this skein's %d.%d, and is left as it is",
			ErrSchema, ver/1000, ver%1000, Major, Minor)
	case app == applicationID && ver/1000 == Major:
		return minor, nil
	case app == applicationID:
		return older, nil
	case app == 0 && ver == 0 && tables == 0:
		return fresh, nil
	case app == 0 && ver == s1Version && s1 == 1:
		return older, nil
	}
	return foreign, nil
}

// short is true when the file is shorter than its header says it is: a
// copy cut short, which SQLite opens and fails on only when it reaches a
// missing page. A file with a write-ahead log may hold pages only there,
// so one with a log is left to SQLite.
func short(h []byte, size int64, path string) bool {
	if fi, err := os.Stat(path + "-wal"); err == nil && fi.Size() > 0 {
		return false
	}
	page := int64(binary.BigEndian.Uint16(h[offPageSize:]))
	if page == 1 {
		page = 65536
	}
	count := int64(binary.BigEndian.Uint32(h[offPageCount:]))
	valid := binary.BigEndian.Uint32(h[offValidFor:]) == binary.BigEndian.Uint32(h[offChange:])
	return valid && count > 0 && size < page*count
}

// fix makes, upgrades or replaces the file, as it finds it under the lock:
// another process may have done it since this one looked.
// The caller holds x.mu, and x.round when held.
func (x *Index) fix(ctx context.Context, held bool) error {
	if !held {
		if !x.round.TryLock() {
			return ErrLocked
		}
		defer x.round.Unlock()
	}
	release, err := x.take()
	if err != nil {
		return err
	}
	defer release()
	v, err := x.inspect(ctx)
	if err != nil {
		return err
	}
	if v == fresh {
		// a copy of an older minor's, to which this one's minors are added
		if from := x.seedFrom(ctx); from != "" && x.seed(ctx, from) == nil {
			if v, err = x.inspect(ctx); err != nil {
				return err
			}
		}
	}
	switch v {
	case current:
		return nil
	case fresh:
		return x.create(ctx)
	case foreign, corrupt:
		if err := x.moveAside(map[verdict]string{foreign: "foreign", corrupt: "corrupt"}[v]); err != nil {
			return err
		}
		return x.create(ctx)
	case older:
		return x.rebuild(ctx, "old")
	case minor:
		return x.upgrade(ctx)
	}
	return fmt.Errorf("index: no way to fix verdict %d", v)
}

// besides are the files SQLite keeps beside a database in WAL mode: its
// log and its shared memory.
var besides = []string{"-wal", "-shm"}

// versioned is the name of an index a skein since the file per schema version keeps for its
// schema, index-<major>.<minor>.db.
var versioned = regexp.MustCompile(`^index-[0-9]+\.[0-9]+\.db$`)

// seedFrom is the index in x.dir this one starts as a copy of, when it has
// none yet: the newest of an older minor of this major, the shared
// index.db among them, so the counts of the transcripts the runtime has
// swept since carry over. "" when there is none: an older major's is kept
// as it is, and this one is made new.
func (x *Index) seedFrom(ctx context.Context) string {
	entries, err := os.ReadDir(x.dir)
	if err != nil {
		return ""
	}
	best, bestVer := "", int64(-1)
	for _, e := range entries {
		n := e.Name()
		if n == File || (n != Shared && !versioned.MatchString(n)) {
			continue
		}
		path := filepath.Join(x.dir, n)
		app, ver, err := versionOf(ctx, path)
		if err != nil || app != applicationID || ver/1000 != Major || ver >= schemaVersion || ver <= bestVer {
			continue
		}
		best, bestVer = path, ver
	}
	return best
}

// versionOf is the application_id and user_version of the database at
// path, read without writing it.
func versionOf(ctx context.Context, path string) (app, ver int64, err error) {
	// read-only by the file's open, so closing it never checkpoints another
	// skein's log into its file
	db := sql.OpenDB(connector{dsn: uri(path) + "?mode=ro&" + plainDSN})
	defer func() { _ = db.Close() }()
	err = db.QueryRowContext(ctx, `SELECT (SELECT application_id FROM pragma_application_id), (SELECT user_version FROM pragma_user_version)`).Scan(&app, &ver)
	return app, ver, classify(err)
}

// seed makes this skein's file a copy of from, read as one snapshot while
// its own skein reads and writes on: the copy is made beside the file and
// renamed into place, so a copy cut short is never taken for an index.
// from is not written.
func (x *Index) seed(ctx context.Context, from string) error {
	tmp := x.path() + ".seed"
	_ = os.Remove(tmp)
	// read-only by the file's open, which VACUUM INTO allows and query_only does not
	db := sql.OpenDB(connector{dsn: uri(from) + "?mode=ro&" + plainDSN})
	_, err := db.ExecContext(ctx, "VACUUM INTO ?", tmp)
	_ = db.Close()
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	for _, ext := range besides {
		if err == nil {
			if rerr := os.Remove(x.path() + ext); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				err = rerr
			}
		}
	}
	if err == nil {
		err = os.Rename(tmp, x.path()) //nolint:forbidigo,gosec // a move of skein's own index files, not a write: go-files has none (ruled kept, #3472)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return classify(err)
}

// aside is where a file set aside goes: index-<tag>-<time>.db.
func (x *Index) aside(tag string) string {
	return filepath.Join(x.dir, fmt.Sprintf("index-%s-%s.db", tag, x.now().UTC().Format(asideStampFmt)))
}

// moveAside renames the file, its log and its shared memory out of the way,
// kept for a person to read.
func (x *Index) moveAside(tag string) error {
	to := x.aside(tag)
	for _, ext := range append([]string{""}, besides...) {
		if err := os.Rename(x.path()+ext, to+ext); err != nil && !errors.Is(err, os.ErrNotExist) { //nolint:forbidigo,gosec // a move of skein's own index files, not a write: go-files has none (ruled kept, #3472)
			return err
		}
	}
	return nil
}

// create makes the schema in a new file. A log or shared memory left beside
// it is removed first: SQLite would replay a stale log into the new file.
func (x *Index) create(ctx context.Context) error {
	for _, ext := range besides {
		if err := os.Remove(x.path() + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	// made by skein first, so it is its owner's alone, as the state is
	f, err := os.OpenFile(x.path(), os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // skein's own state
	if err != nil {
		return err
	}
	_ = f.Close()
	return x.onPlain(ctx, func(c *sql.Conn) error { return x.makeSchema(ctx, c) })
}

// rebuild copies the file aside as index-<tag>-<time>.db, kept and
// attachable, then empties it and makes the schema in the same file: a
// process holding it open re-prepares and reads on, never writing to an
// orphaned inode. A file that can't be copied is damaged,
// and is moved aside instead.
func (x *Index) rebuild(ctx context.Context, tag string) error {
	to := x.aside(tag)
	err := x.onPlain(ctx, func(c *sql.Conn) error {
		if _, err := c.ExecContext(ctx, "VACUUM INTO ?", to); err != nil {
			return classify(err)
		}
		rows, err := c.QueryContext(ctx, `SELECT type, name FROM sqlite_master
			WHERE type IN ('view', 'table') AND name NOT LIKE 'sqlite_%' ORDER BY type = 'table'`)
		if err != nil {
			return err
		}
		var drops []string
		for rows.Next() {
			var typ, name string
			if err := rows.Scan(&typ, &name); err != nil {
				_ = rows.Close()
				return err
			}
			drops = append(drops, fmt.Sprintf(`DROP %s "%s"`, strings.ToUpper(typ), strings.ReplaceAll(name, `"`, `""`)))
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, d := range drops {
			if _, err := c.ExecContext(ctx, d); err != nil {
				return err
			}
		}
		// auto_vacuum changes only through a VACUUM once a file has tables
		for _, s := range []string{"PRAGMA user_version = 0", "PRAGMA application_id = 0", "PRAGMA auto_vacuum = INCREMENTAL", "VACUUM"} {
			if _, err := c.ExecContext(ctx, s); err != nil {
				return err
			}
		}
		return x.makeSchema(ctx, c)
	})
	if errors.Is(err, ErrCorrupt) {
		if err := x.moveAside("corrupt"); err != nil {
			return err
		}
		return x.create(ctx)
	}
	return err
}

// upgrade applies the minors this skein knows and the file does not, in
// one transaction: each additive (a table, a nullable column, a view, an
// index) and idempotent, so a file one stopped part way is finished.
func (x *Index) upgrade(ctx context.Context) error {
	return x.onPlain(ctx, func(c *sql.Conn) error {
		var ver int
		if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&ver); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			return err
		}
		err := applyMinors(ctx, c, ver%1000)
		for k, v := range map[string]string{metaSchema: fmt.Sprintf("%d.%d", Major, Minor), metaReadme: readme} {
			if err == nil {
				_, err = c.ExecContext(ctx, stMetaSet, sql.Named("key", k), sql.Named("value", v))
			}
		}
		if err == nil {
			_, err = c.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
		}
		if err == nil {
			_, err = c.ExecContext(ctx, "COMMIT")
		}
		if err != nil {
			_, _ = c.ExecContext(ctx, "ROLLBACK")
		}
		return err
	})
}

// applyMinors runs the steps of every minor past from, in order.
func applyMinors(ctx context.Context, c *sql.Conn, from int) error {
	for m := from + 1; m < len(minors); m++ {
		for _, s := range minors[m] {
			if s.column != "" {
				var n int
				if err := c.QueryRowContext(ctx, stHasColumn, sql.Named("table", s.table), sql.Named("column", s.column)).Scan(&n); err != nil {
					return err
				}
				if n > 0 {
					continue
				}
			}
			if _, err := c.ExecContext(ctx, s.sql); err != nil {
				return fmt.Errorf("schema %d.%d: %w", Major, m, err)
			}
		}
	}
	return nil
}

// onPlain runs fn on one unchecked connection to the file, for making and
// rebuilding it: the checked ones refuse a file of no schema.
func (x *Index) onPlain(ctx context.Context, fn func(*sql.Conn) error) error {
	db := sql.OpenDB(connector{dsn: x.dsn(plainDSN)})
	defer func() { _ = db.Close() }()
	c, err := db.Conn(ctx)
	if err != nil {
		return classify(err)
	}
	defer func() { _ = c.Close() }()
	return classify(fn(c))
}

// makeSchema makes the schema on an empty file in one transaction, marks
// it skein's, and checkpoints the log so the header on disk says so.
func (x *Index) makeSchema(ctx context.Context, c *sql.Conn) error {
	for _, s := range []string{"PRAGMA auto_vacuum = INCREMENTAL", "PRAGMA journal_mode = WAL"} {
		if _, err := c.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	if _, err := c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	stmts, replay := made.get()
	if !replay {
		stmts = []string{tables, views, childIndexes}
	}
	stmts = append(stmts, fmt.Sprintf("PRAGMA application_id = %d", applicationID), fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
	for _, s := range stmts {
		if _, err := c.ExecContext(ctx, s); err != nil {
			_, _ = c.ExecContext(ctx, "ROLLBACK")
			return err
		}
	}
	var kept []string
	if !replay {
		err := applyMinors(ctx, c, 0)
		if err == nil {
			kept, err = madeOf(ctx, c)
		}
		if err != nil {
			_, _ = c.ExecContext(ctx, "ROLLBACK")
			return err
		}
	}
	host, _ := os.Hostname()
	for k, v := range map[string]string{
		metaSchema:  fmt.Sprintf("%d.%d", Major, Minor),
		metaMachine: x.o.Machine,
		metaUnits:   "every *_at is Unix milliseconds UTC; from_day is YYYY-MM-DD",
		metaReadme:  readme,
		metaBuiltBy: host,
		metaBuiltAt: fmt.Sprint(ms(x.now())),
	} {
		if _, err := c.ExecContext(ctx, stMetaSet, sql.Named("key", k), sql.Named("value", v)); err != nil {
			_, _ = c.ExecContext(ctx, "ROLLBACK")
			return err
		}
	}
	if _, err := c.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	made.set(kept)
	_, err := c.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

// made is the schema the first make in this process left, its statements
// in the order they were made, which a later make runs instead of 2.0's
// and the minors': the same schema, with no ALTER TABLE, each of which
// parses the whole schema again. Under the race detector the minors were
// 65 ms of each new index, and the package's tests make one in nearly
// every test.
var made schemaMemo

type schemaMemo struct {
	mu    sync.Mutex
	stmts []string
}

func (m *schemaMemo) get() ([]string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.stmts), m.stmts != nil
}

func (m *schemaMemo) set(stmts []string) {
	if stmts == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stmts = stmts
}

// madeOf is every statement of c's schema in the order it was made. An
// index SQLite makes for a key has none: its table's statement makes it.
func madeOf(ctx context.Context, c *sql.Conn) ([]string, error) {
	rows, err := c.QueryContext(ctx, "SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// readme is meta's readme: what the index holds, and what it never does.
const readme = "skein's derived index: counts, times, ids and names read from Claude's transcripts, " +
	"the spool and skein's ledger. No prompt, reply, message, tool input or output is kept; " +
	"a target, a name, a label passed redaction first."

// An Other is an index another skein keeps in the folder: the shared
// index.db of the skeins before the file per schema version, or another version's own.
type Other struct {
	Name    string
	Version string // major.minor, "" where it could not be read
	Bytes   int64  // the file and its log
	Written time.Time
	// Due is unwritten past the keep: the next upkeep removes it, unless
	// its lock is held then.
	Due bool
}

// Others are the indexes in dir that are not this skein's, by name: each
// is kept for the skein that opens it while that skein writes it, and is
// due for removal once nothing has for keepDays as at now.
func Others(ctx context.Context, dir string, keepDays int, now time.Time) []Other {
	var out []Other
	for _, n := range others(dir) {
		path := filepath.Join(dir, n)
		written, bytes, err := lastWrite(path)
		if err != nil {
			continue
		}
		o := Other{Name: n, Bytes: bytes, Written: written, Due: unwritten(written, keepDays, now)}
		if app, ver, err := versionOf(ctx, path); err == nil && app == applicationID {
			o.Version = fmt.Sprintf("%d.%d", ver/1000, ver%1000)
		}
		out = append(out, o)
	}
	return out
}

// others are the names of the indexes in dir that are not this skein's.
func others(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if n := e.Name(); n != File && (n == Shared || versioned.MatchString(n)) {
			out = append(out, n)
		}
	}
	return out
}

// lastWrite is when the index at path was last written, and its bytes with
// its log's. A log counts only while it holds frames: a reader's open
// leaves an empty one, and a read is not a write.
func lastWrite(path string) (time.Time, int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return time.Time{}, 0, err
	}
	at, n := fi.ModTime(), fi.Size()
	if wal, err := os.Stat(path + "-wal"); err == nil && wal.Size() > 0 {
		n += wal.Size()
		if wal.ModTime().After(at) {
			at = wal.ModTime()
		}
	}
	return at, n, nil
}

// unwritten is whether written is further back than keepDays from now.
func unwritten(written time.Time, keepDays int, now time.Time) bool {
	return written.Before(now.AddDate(0, 0, -keepDays))
}

// lockOf is the lock the skein that keeps the index name takes: lock for
// the shared index.db, index-<major>.<minor>.lock for a version's own.
func lockOf(name string) string {
	if name == Shared {
		return "lock"
	}
	return strings.TrimSuffix(name, ".db") + ".lock"
}

// retire removes each other skein's index in x.dir that nothing has
// written for KeepDays, with its log and its shared memory, each only while
// this skein holds that index's lock: a skein that holds it is writing it
// now. The lock file stays, as go-files lock leaves it: removing it races
// every process that has it open. Never this skein's own.
func (x *Index) retire(now time.Time) {
	for _, n := range others(x.dir) {
		path := filepath.Join(x.dir, n)
		written, _, err := lastWrite(path)
		if err != nil || !unwritten(written, x.o.KeepDays, now) {
			continue
		}
		l, err := lock.Take(filepath.Join(x.dir, lockOf(n)), "")
		if err != nil {
			continue
		}
		for _, ext := range append([]string{""}, besides...) {
			if err := os.Remove(path + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
				_ = x.count(err)
			}
		}
		_ = l.Release()
	}
}
