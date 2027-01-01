//go:build cgo

package store

// Compaction: a DuckDB delete frees blocks inside the file but never makes
// the file smaller, so a database whose sweep deleted rows gives the space
// back only when a fresh copy takes its place. The copy is read from one
// snapshot while the writer goes on, recording what it commits (record.go);
// then, in one job of the writer's own, those statements are run
// again on the copy, the two are compared table by table, and the copy is
// put in the file's place under the same *sql.DB (swap.go). That job begins
// only when no request waits, and a request that comes during it waits for
// it alone: it gives up past the rule's hold. Anything that
// fails before the swap removes the copy and leaves the file as it was.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Compactor = (*Writer)(nil)

// compactSuffix is the copy's file name after the database's.
const compactSuffix = ".compact-part"

// Compact puts a fresh copy of the database in its file's place once at
// least rule.MinFree of its blocks are free, so the file is no bigger than
// what it holds. It holds the writer, and every read that asks for a
// connection, for one job at the end, never longer than rule.Hold: past it,
// or past rule.MaxReplay statements committed during the copy, it gives up.
// It waits first for any other backup or compaction to end.
// A compaction that does not run says why in Skipped; one that fails
// before the swap leaves the file as it was. Close stops one under way.
func (w *Writer) Compact(ctx context.Context, rule spec.CompactRule) (out spec.Compacted, err error) {
	began := time.Now()
	defer func() { err = errors.Join(err, w.letGo(ctx)) }()
	defer func() { out.Took = time.Since(began) }()
	step := func(what string) { w.compactions.step(began, what) }
	if w.s.hot == nil {
		return out, errors.New("this database's connections can't be swapped, so it is not compacted")
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	if !w.compacting.CompareAndSwap(nil, &stop) {
		return out, errors.New("a compaction of this database is already running")
	}
	defer w.compacting.Store(nil)
	name, path, err := whereIs(ctx, w.s.db)
	if err != nil {
		return out, err
	}
	if out.Blocks, out.Free, err = blocks(ctx, w.s.db); err != nil {
		return out, err
	}
	if out.Before, err = FileSize(path); err != nil {
		return out, fmt.Errorf("weigh the database's file: %w", err)
	}
	if out.Blocks == 0 || float64(out.Free) < rule.MinFree*float64(out.Blocks) {
		out.Skipped = fmt.Sprintf("%d of its %d blocks are free, under %.0f%%", out.Free, out.Blocks, rule.MinFree*100)
		return out, nil
	}
	done, err := copyTurn(ctx)
	if err != nil {
		return out, err
	}
	defer done()
	if why := noRoom(rule, out); why != "" {
		out.Skipped = why
		return out, nil
	}
	step("begin the copy")
	defer func() { w.compactions.end(time.Now(), time.Since(began), err) }()
	c := &compaction{w: w, name: name, path: path, part: path + compactSuffix, rule: rule,
		rec: &recorder{max: rule.MaxReplay}}
	defer func() { err = errors.Join(err, c.cleanUp()) }()
	if err := c.begin(ctx); err != nil {
		return out, fmt.Errorf("begin the copy: %w", err)
	}
	if w.begun != nil {
		w.begun()
	}
	step("copy the file")
	if err := c.copyOut(ctx); err != nil {
		return out, fmt.Errorf("copy the database: %w", err)
	}
	if w.copied != nil {
		w.copied()
	}
	step("replay and swap")
	if out.Replayed, err = c.finish(ctx); err != nil {
		return out, err
	}
	if out.After, err = FileSize(path); err != nil {
		return out, fmt.Errorf("weigh the compacted file: %w", err)
	}
	return out, nil
}

// A compaction is one Compact under way: the snapshot it copies, the
// sequences' values there, and the copy opened on its own.
type compaction struct {
	w                *Writer
	name, path, part string
	rule             spec.CompactRule
	rec              *recorder
	conn             *sql.Conn
	tx               *sql.Tx
	seqs             map[string]int64
	unused           map[string]int64
	fresh            *sql.DB
}

// begin, in one job of the writer, opens the snapshot the copy is read
// from and reads the sequences' values there, and where each one that has
// given none starts, then starts recording what
// the writer commits: no write commits between the snapshot and the
// recording's first line.
func (c *compaction) begin(ctx context.Context) error {
	if err := removePart(c.part); err != nil {
		return err
	}
	return c.w.alone(ctx, "compaction: begin the copy", func(context.Context) (err error) {
		if c.conn, err = c.w.s.db.Conn(ctx); err != nil {
			return err
		}
		if c.tx, err = c.conn.BeginTx(ctx, nil); err != nil {
			return err
		}
		if c.seqs, err = sequences(ctx, c.tx, c.name); err != nil {
			return err
		}
		if c.unused, err = unusedSequences(ctx, c.tx, c.name); err != nil {
			return err
		}
		c.w.s.hot.rec.Store(c.rec)
		return nil
	})
}

// copyOut copies the database from the snapshot into the copy's file while
// the writer goes on (copy.go), the copy opened on its own, its sequences
// set back to the snapshot's: DuckDB writes a sequence's value as it is
// now, not as the snapshot saw it. A sequence that had given no value at
// the snapshot starts where it was made to, since one that has given
// values while the copy was written out can't be set back to none.
func (c *compaction) copyOut(ctx context.Context) error {
	defer c.w.s.hot.whole()()
	if err := exportDatabase(ctx, c.tx, c.part+exportSuffix); err != nil {
		return err
	}
	if err := startSequencesAt(c.part+exportSuffix, c.unused); err != nil {
		return err
	}
	if err := c.tx.Commit(); err != nil {
		return err
	}
	c.tx = nil
	// the connection is the file's: the swap waits for every one to close
	conn := c.conn
	c.conn = nil
	if err := conn.Close(); err != nil {
		return err
	}
	var err error
	if c.fresh, err = importDatabase(ctx, c.part, c.part+exportSuffix, copyShares()); err != nil {
		return err
	}
	if err := removeExport(c.part); err != nil {
		return err
	}
	for seq, v := range c.seqs {
		if _, err := c.fresh.ExecContext(ctx, `SELECT setval($1, $2)`, seq, v); err != nil {
			return fmt.Errorf("set the copy's sequence %s: %w", seq, err)
		}
	}
	// the sequences are written into the copy's file here, as its rows are by
	// now, so its close in the writer's hold writes only the replay
	if _, err := c.fresh.ExecContext(ctx, `CHECKPOINT`); err != nil {
		return fmt.Errorf("write the copy's file: %w", err)
	}
	return nil
}

// finish, in one job of the writer, stops the recording, runs what the
// writer committed during the copy again on it, compares the two, and puts
// the copy in the file's place: every step within the rule's hold, the
// replay and the comparison cut short at its end, or the file stays as it
// was. It answers how many statements it ran again.
func (c *compaction) finish(ctx context.Context) (replayed int, err error) {
	err = c.w.alone(ctx, "compaction: replay and swap", func(context.Context) error {
		held := time.Now()
		hold, cancel := context.WithDeadline(ctx, held.Add(c.rule.Hold))
		defer cancel()
		// a statement cut short answers the driver's own error: the hold's
		// end is what it is said as
		cut := func(err error) error {
			if !errors.Is(hold.Err(), context.DeadlineExceeded) {
				return err
			}
			return fmt.Errorf("the copy took %s of the writer, past its hold of %s: %w", time.Since(held).Round(time.Millisecond), c.rule.Hold, context.DeadlineExceeded)
		}
		c.w.s.hot.rec.CompareAndSwap(c.rec, nil)
		stmts, over := c.rec.take()
		if over {
			return fmt.Errorf("the writer committed more than %d statements while the copy was made", c.rule.MaxReplay)
		}
		replayed = len(stmts)
		if err := replay(hold, c.fresh, stmts); err != nil {
			return cut(fmt.Errorf("run the writer's statements again on the copy: %w", err))
		}
		if err := holdsTheSame(hold, c.w.s.db, c.fresh, c.name); err != nil {
			return cut(err)
		}
		fresh := c.fresh
		c.fresh = nil
		if err := closeBounded(c.part, c.w.s.hot.within(), fresh); err != nil {
			return fmt.Errorf("close the copy: %w", err)
		}
		if took := time.Since(held); took > c.rule.Hold {
			return fmt.Errorf("the copy took %s of the writer, past its hold of %s", took.Round(time.Millisecond), c.rule.Hold)
		}
		swapped, err := c.w.s.hot.swap(c.w.s.db, held.Add(c.rule.Hold), func() error {
			// the file's log is written into it as it closes: one left over
			// would be run again on the copy at its open
			if _, err := os.Stat(c.path + ".wal"); !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("the database's log is still beside it after its close (%w)", err)
			}
			return os.Rename(c.part, c.path) //nolint:forbidigo // the copy is a whole database DuckDB wrote and closed: the swap is this rename, not a file written
		})
		if !swapped && err == nil {
			err = errors.New("the copy was not put in the file's place")
		}
		return err
	})
	return replayed, err
}

// cleanUp lets go of whatever the compaction still holds and removes the
// copy where it was not put in the file's place.
func (c *compaction) cleanUp() error {
	c.w.s.hot.rec.CompareAndSwap(c.rec, nil)
	var errs []error
	if c.tx != nil {
		if err := c.tx.Rollback(); !errors.Is(err, sql.ErrTxDone) {
			errs = append(errs, err)
		}
	}
	if c.conn != nil {
		errs = append(errs, c.conn.Close())
	}
	if c.fresh != nil {
		errs = append(errs, closeBounded(c.part, c.w.s.hot.within(), c.fresh))
	}
	return errors.Join(append(errs, removePart(c.part))...)
}

// noRoom says why the disk can't take the copy out would make: where its
// free space is unread, or under twice what the file's used blocks take;
// "" where it can, or where the rule reads no disk.
func noRoom(rule spec.CompactRule, out spec.Compacted) string {
	if rule.Disk == nil {
		return ""
	}
	d := rule.Disk()
	if d.Free == nil {
		return "the free space of its disk is unread: " + d.Unread
	}
	need := 2 * out.Before * (out.Blocks - out.Free) / out.Blocks
	if *d.Free < need {
		return fmt.Sprintf("its disk has %d bytes free, under the %d its copy needs twice over", *d.Free, need)
	}
	return ""
}

// whereIs is the name of db's database and the path of its file.
func whereIs(ctx context.Context, db *sql.DB) (name, path string, err error) {
	var p sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT database_name, path FROM duckdb_databases() WHERE database_name = current_database()`).
		Scan(&name, &p); err != nil {
		return "", "", fmt.Errorf("find the database's file: %w", err)
	}
	if p.String == "" {
		return "", "", errors.New("a database in memory has no file to compact")
	}
	return name, p.String, nil
}

// blocks are the database's blocks and how many of them are free.
func blocks(ctx context.Context, db *sql.DB) (total, free int64, err error) {
	if err := db.QueryRowContext(ctx, `SELECT total_blocks, free_blocks FROM pragma_database_size() WHERE database_name = current_database()`).
		Scan(&total, &free); err != nil {
		return 0, 0, fmt.Errorf("count the database's free blocks: %w", err)
	}
	return total, free, nil
}

// sequences are the last values of database name's sequences that have
// given one, by name.
func sequences(ctx context.Context, q rowsDB, name string) (map[string]int64, error) {
	return readSequences(ctx, q, `SELECT sequence_name, last_value FROM duckdb_sequences() WHERE database_name = $1 AND last_value IS NOT NULL`, name)
}

// unusedSequences are where database name's sequences that have given no
// value start, by name.
func unusedSequences(ctx context.Context, q rowsDB, name string) (map[string]int64, error) {
	return readSequences(ctx, q, `SELECT sequence_name, start_value FROM duckdb_sequences() WHERE database_name = $1 AND last_value IS NULL`, name)
}

// readSequences is query's rows, a sequence's name and a value, by name.
func readSequences(ctx context.Context, q rowsDB, query, name string) (out map[string]int64, err error) {
	rows, err := q.QueryContext(ctx, query, name)
	if err != nil {
		return nil, fmt.Errorf("read the sequences: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = map[string]int64{}
	for rows.Next() {
		var n string
		var v int64
		if err := rows.Scan(&n, &v); err != nil {
			return nil, err
		}
		out[n] = v
	}
	return out, rows.Err()
}

// replay runs stmts on db in one transaction, in their order.
func replay(ctx context.Context, db *sql.DB, stmts []recorded) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	for _, s := range stmts {
		args := values(s.args)
		if !s.query {
			if _, err := tx.ExecContext(ctx, s.q, args...); err != nil {
				return err
			}
			continue
		}
		rows, err := tx.QueryContext(ctx, s.q, args...)
		if err != nil {
			return err
		}
		for rows.Next() { // a RETURNING write's rows are read to their end; its values are the live file's already
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// values are a statement's recorded values as database/sql takes them.
func values(args []driver.NamedValue) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if a.Name != "" {
			out[i] = sql.Named(a.Name, a.Value)
			continue
		}
		out[i] = a.Value
	}
	return out
}

// holdsTheSame is nil when fresh holds what live does: the same tables, each with
// the same count of rows, and the same sequences' values, none of them
// given in one and not the other. It is read while
// the writer is held, so live does not move under it.
func holdsTheSame(ctx context.Context, live, fresh *sql.DB, name string) error {
	lt, err := countRows(ctx, live)
	if err != nil {
		return fmt.Errorf("count the database's rows: %w", err)
	}
	ft, err := countRows(ctx, fresh)
	if err != nil {
		return fmt.Errorf("count the copy's rows: %w", err)
	}
	for t, n := range lt {
		if m, ok := ft[t]; !ok || m != n {
			return fmt.Errorf("the copy's %s holds %d rows where the database's holds %d", t, m, n)
		}
	}
	if len(ft) != len(lt) {
		return fmt.Errorf("the copy holds %d tables where the database holds %d", len(ft), len(lt))
	}
	ls, err := sequences(ctx, live, name)
	if err != nil {
		return err
	}
	var freshName string
	if err := fresh.QueryRowContext(ctx, `SELECT current_database()`).Scan(&freshName); err != nil {
		return err
	}
	fs, err := sequences(ctx, fresh, freshName)
	if err != nil {
		return err
	}
	for s, v := range ls {
		if fs[s] != v {
			return fmt.Errorf("the copy's sequence %s is at %d where the database's is at %d", s, fs[s], v)
		}
	}
	for s, v := range fs {
		if _, ok := ls[s]; !ok {
			return fmt.Errorf("the copy's sequence %s is at %d where the database's has given no value", s, v)
		}
	}
	return nil
}

// countRows is each table of db's main schema and its count of rows.
func countRows(ctx context.Context, db *sql.DB) (_ map[string]int64, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if rerr := tx.Rollback(); !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, rerr)
		}
	}()
	names, err := tableNames(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(names))
	for _, t := range names {
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM "`+strings.ReplaceAll(t, `"`, `""`)+`"`).Scan(&n); err != nil { // a table name the database gave, quoted
			return nil, err
		}
		out[t] = n
	}
	return out, nil
}

// compactions is what a writer's compactions are doing and last did, as the
// Engine's account of its jobs shows them.
type compactions struct {
	mu     sync.Mutex
	since  time.Time // the one under way began, zero while none runs
	what   string
	lastAt time.Time // the last one that ran ended, zero before any
	took   time.Duration
	failed string // why the last one failed, "" where it did not
}

// step says the compaction that began at since is doing what.
func (c *compactions) step(since time.Time, what string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.since, c.what = since, what
}

// end says the compaction under way ended at at, having taken took, and
// failed with err where it is not nil.
func (c *compactions) end(at time.Time, took time.Duration, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.since, c.what, c.lastAt, c.took, c.failed = time.Time{}, "", at, took, ""
	if err != nil {
		c.failed = at.UTC().Format(time.RFC3339) + ": " + err.Error()
	}
}

// state is the compactions' row of the writer's jobs, and false while none
// has run or runs.
func (c *compactions) state() (spec.JobState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.since.IsZero() && c.lastAt.IsZero() {
		return spec.JobState{}, false
	}
	s := spec.JobState{Name: "compaction"}
	if !c.since.IsZero() {
		since := c.since
		s.BusySince, s.BusyWith = &since, c.what
	}
	if !c.lastAt.IsZero() {
		at, took := c.lastAt, c.took
		s.LastAt, s.LastUnit = &at, &took
	}
	s.Failed = c.failed
	return s, true
}
