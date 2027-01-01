//go:build cgo

package store

import (
	"cmp"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The hot statements are the few run again and again, with the same text
// and new values each time: the writer's a work piece's two statements, a
// session's row, an event's row, a binding's, what an agent shows and the row
// of the message that asked; and the reads the Engine makes again each time a
// commit moved them, a fleet's or an agent's bindings, held notes, launches,
// started configs, holds, queue and held starts. DuckDB parses, binds and plans a statement
// each time it is run by its text, and for these that was most of what
// they cost. A connection prepares each hot statement once, the first time
// it runs, and runs it again from there; every other statement is planned
// each time, as before. A transaction's BEGIN and COMMIT are hot too.
//
// What being prepared saves is the reading of the text, and the planning
// where DuckDB keeps the plan. It keeps none, and plans again on each run:
//   - where a parameter is in a WHERE, which it puts into the table's scan;
//   - for an ON CONFLICT;
//   - where a value is not of the type it was planned for.
//
// So a plain INSERT alone is planned once, and only where:
//   - a NULL, which has no type, is written in its text: it is prepared once
//     for each set of its values that are NULL (nullShape);
//   - a value for a JSON column is CAST(? AS VARCHAR) in the text, and a
//     uint64, which database/sql hands on as an int64, CAST(? AS BIGINT).
//
// A row that may be held is put by one: it is asked for first, or put plain
// (putNew). A row put in place of another is an UPDATE, then an INSERT where
// no row was there (upsert), which one writer makes safe: the UPDATE is
// planned on each run too, and an agent's state takes a third of the time.
//
// The prepared statements are the connection's own: database/sql hands a
// connection to one goroutine at a time, so none is shared across the
// writer's goroutines, and each is closed when its connection closes. The
// writer's transactions run on whichever connection the pool gives, so each
// connection the pool opens prepares its own.

// hotTexts is the statements marked hot, and for a plain INSERT how many
// values it takes, 0 for any other: what shaped writes NULLs for. hot writes
// it while the package's variables are made, before any connection opens, and
// nothing writes it after.
var hotTexts = map[string]int{} //nolint:gochecknoglobals // filled once as the package starts, read only after

// hot marks q a hot statement and is q.
func hot(q string) string {
	hotTexts[q] = 0
	if strings.HasPrefix(q, "INSERT") && !strings.Contains(q, "ON CONFLICT") {
		hotTexts[q] = strings.Count(q, "?")
	}
	return q
}

// isHot is whether q is marked hot.
func isHot(q string) bool {
	_, ok := hotTexts[q]
	return ok
}

// A transaction's two ends. A ROLLBACK is rare, and runs by its text.
var (
	txBegin  = hot(`BEGIN TRANSACTION`)  //nolint:gochecknoglobals // a statement's text, hot
	txCommit = hot(`COMMIT TRANSACTION`) //nolint:gochecknoglobals // a statement's text, hot
)

// maxShapes is how many shapes of one hot statement a connection keeps
// prepared, each some memory of DuckDB's. A run of one more binds its NULLs,
// and is planned again.
const maxShapes = 16

// maxValues is how many values a shape has a bit for. A statement of more
// binds its NULLs.
const maxValues = 64

// A nullShape is a hot statement with the same of its values NULL, as it is
// prepared: the statement, and a bit for each value that is NULL.
type nullShape struct {
	q     string
	nulls uint64
}

// text is the shape's statement, each of its NULLs in place of its "?".
func (s nullShape) text() string {
	if s.nulls == 0 {
		return s.q
	}
	var b strings.Builder
	for i, part := range strings.Split(s.q, "?") {
		switch {
		case i == 0:
		case s.nulls&(1<<(i-1)) != 0:
			b.WriteString("NULL")
		default:
			b.WriteString("?")
		}
		b.WriteString(part)
	}
	return b.String()
}

// shaped is the shape of the hot statement q run with args, and the values
// left to bind. Any but a plain INSERT has one shape, its NULLs bound: it is
// planned on every run all the same.
func (c *hotConn) shaped(q string, args []driver.NamedValue) (nullShape, []driver.NamedValue) {
	s := nullShape{q: q}
	if hotTexts[q] != len(args) || len(args) > maxValues {
		return s, args
	}
	var bound []driver.NamedValue
	for i, a := range args {
		if a.Value == nil {
			s.nulls |= 1 << i
			continue
		}
		a.Ordinal = len(bound) + 1
		bound = append(bound, a)
	}
	if _, ok := c.stmts[s]; !ok && c.shapes[q] >= maxShapes {
		return nullShape{q: q}, args
	}
	return s, bound
}

// preparing is a connector whose connections prepare the hot statements once
// each. It also lets a compaction put a fresh file in the database's place
// under the same *sql.DB (swap.go), and record the writer's statements
// while the copy is made (record.go).
type preparing struct {
	// path is the database's file, absolute, "" for one in memory.
	path string
	// mu holds inner, gen, open, swapping, hung, why, again and shut.
	mu sync.Mutex
	// inner is the driver's connector of the file now in place, nil where it
	// did not open again after a swap, and gen its generation: a swap raises
	// it, and a connection of an older one is never handed out again.
	inner driver.Connector
	gen   uint64
	// open counts the connections of each generation not yet closed.
	open map[uint64]int
	// swapping, while a swap runs or the file is opened again, is closed as
	// it ends: a connection asked for meanwhile waits for it.
	swapping chan struct{}
	// why is how the last opening after a swap failed, nil where it did not,
	// and again is when the next try may start (reopen.go).
	why   error
	again time.Time
	// reopenEvery, when not zero, is the pause between two tries instead of
	// reopenPause: the tests set it.
	reopenEvery time.Duration
	// shut is that the database was closed: its file is not opened again.
	shut bool
	// tell, where set, is told when the file is not open, and when it is
	// again (TellFile).
	tell atomic.Pointer[func(err error)]
	// remake is a connector of the file at the database's path again.
	remake func() (driver.Connector, error)
	// closeWithin, when not zero, is how long a close of the file is waited
	// for instead of within's own: the tests set it.
	closeWithin time.Duration
	// hung, once a swap's close has not returned in time, is closed as it
	// does: until then Close says the file is not closed.
	hung <-chan struct{}
	// rec, while a compaction copies, is where the writer's statements go.
	rec atomic.Pointer[recorder]
	// bound is the memory the database is held to (its share), which a
	// statement DuckDB refuses for want of memory is said with (atBound).
	bound int64
	// wholes counts the whole reads under way, filled is that one ended and
	// its blocks were not given back yet, and letGone counts the times they
	// were (wholeread.go).
	wholes  atomic.Int64
	filled  atomic.Bool
	letGone atomic.Int64
	// prepared and reused count, over every connection, the hot statements
	// prepared and the runs that reused one, and ran every statement run
	// without rows: the tests read them.
	prepared, reused, ran atomic.Int64
}

// within is how long a close of the database is waited for: closeWait and a
// second more, which leaves closeOnce to say a read holds it.
func (c *preparing) within() time.Duration {
	return cmp.Or(c.closeWithin, closeWait+time.Second)
}

// Driver is the driver of the connector it wraps, nil while its file is not
// open.
func (c *preparing) Driver() driver.Driver {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inner == nil {
		return nil
	}
	return c.inner.Driver()
}

// Connect opens a connection of the connector it wraps, its hot statements
// prepared as they first run; while a swap runs, it waits for its end, and
// where the file did not open again after one it has it tried again. A
// connection that can't run a prepared statement by its own methods is
// handed back as it is.
func (c *preparing) Connect(ctx context.Context) (driver.Conn, error) {
	c.mu.Lock()
	for c.swapping != nil || c.inner == nil {
		var ch <-chan struct{} = c.swapping
		if c.swapping == nil {
			if err := c.notOpen(); err != nil {
				c.mu.Unlock()
				return nil, err
			}
			ch = c.reopening()
		}
		c.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		c.mu.Lock()
	}
	inner, gen := c.inner, c.gen
	c.open[gen]++
	c.mu.Unlock()
	conn, err := inner.Connect(ctx)
	if err != nil {
		c.closed(gen)
		return nil, err
	}
	in, ok := conn.(innerConn)
	if !ok {
		return &plainConn{Conn: conn, by: c, gen: gen}, nil
	}
	return &hotConn{innerConn: in, by: c, gen: gen, stmts: map[nullShape]driver.Stmt{}, shapes: map[string]int{}, open: map[nullShape]bool{}}, nil
}

// closed counts a connection of gen closed.
func (c *preparing) closed(gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open[gen]--; c.open[gen] <= 0 {
		delete(c.open, gen)
	}
}

// current is whether gen is the generation now in place.
func (c *preparing) current(gen uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return gen == c.gen
}

// Close closes the connector it wraps, which database/sql does as the
// database closes. An opening of the file under way ends first, and none
// begins after it.
func (c *preparing) Close() error {
	c.mu.Lock()
	c.shut = true
	for c.swapping != nil {
		ch := c.swapping
		c.mu.Unlock()
		<-ch
		c.mu.Lock()
	}
	inner, hung := c.inner, c.hung
	c.mu.Unlock()
	if hung != nil {
		select {
		case <-hung:
		default:
			return fmt.Errorf("%w: %s", spec.ErrNotClosed, c.path)
		}
	}
	if cl, ok := inner.(io.Closer); ok {
		return cl.Close()
	}
	return nil
}

// plainConn is a connection that runs no prepared statement, counted as
// open until it closes.
type plainConn struct {
	driver.Conn
	by  *preparing
	gen uint64
}

// Close closes the connection and counts it closed.
func (c *plainConn) Close() error {
	defer c.by.closed(c.gen)
	return c.Conn.Close()
}

// innerConn is what the driver's connection does, every method database/sql
// asks of it.
type innerConn interface {
	driver.Conn
	driver.ExecerContext
	driver.QueryerContext
	driver.ConnPrepareContext
	driver.ConnBeginTx
	driver.NamedValueChecker
}

// hotConn is a connection that keeps its hot statements prepared.
type hotConn struct {
	innerConn
	by    *preparing
	gen   uint64
	stmts map[nullShape]driver.Stmt
	// shapes counts each hot statement's in stmts.
	shapes map[string]int
	// open is the hot reads whose prepared statement has rows not yet
	// closed: the driver refuses to run a statement again, or close it,
	// before then, so a second read of the same shape meanwhile is planned
	// as any other statement is.
	open map[nullShape]bool
	// unended is that a BEGIN, a COMMIT or a ROLLBACK failed on it, so
	// DuckDB's transaction may still be open, though the driver takes the
	// connection for a free one: a BEGIN whose caller gives up as it runs is
	// interrupted once the transaction is open. It then goes back to no pool.
	unended bool
}

// errTxOptions is a transaction asked for in a way DuckDB has none of.
var errTxOptions = errors.New("a transaction here is neither read-only nor of a named isolation level")

// BeginTx begins a transaction as the driver does, from a prepared BEGIN, a
// failure marking the connection unended.
func (c *hotConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts != (driver.TxOptions{}) {
		return nil, errTxOptions
	}
	if err := c.ended(c.runHot(ctx, txBegin)); err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	return hotTx{
		commit: func() error { return c.ended(c.runHot(ctx, txCommit)) },
		rollback: func() error {
			_, err := c.innerConn.ExecContext(ctx, `ROLLBACK`, nil)
			return c.ended(err)
		},
	}, nil
}

// runHot runs q, a hot statement of no values, from its prepared statement.
func (c *hotConn) runHot(ctx context.Context, q string) error {
	st, err := c.stmt(ctx, nullShape{q: q})
	if err != nil {
		return err
	}
	run, ok := st.(driver.StmtExecContext)
	if !ok {
		_, err = c.innerConn.ExecContext(ctx, q, nil)
		return err
	}
	_, err = run.ExecContext(ctx, nil)
	return err
}

// hotTx is a connection's transaction, an end that fails marking the
// connection unended. A caller that gives up stops neither end.
type hotTx struct{ commit, rollback func() error }

// Commit commits it, from a prepared COMMIT.
func (t hotTx) Commit() error { return t.commit() }

// Rollback rolls it back, by the statement's text: one prepared would be
// planned in the transaction, which a failure may have aborted.
func (t hotTx) Rollback() error { return t.rollback() }

// ended is err, how a transaction's end went.
func (c *hotConn) ended(err error) error {
	if err != nil {
		c.unended = true
	}
	return err
}

// stmt is the connection's prepared statement of the shape s, prepared the
// first time it runs.
func (c *hotConn) stmt(ctx context.Context, s nullShape) (driver.Stmt, error) {
	if st, ok := c.stmts[s]; ok {
		c.by.reused.Add(1)
		return st, nil
	}
	st, err := c.PrepareContext(ctx, s.text())
	if err != nil {
		return nil, err
	}
	c.stmts[s] = st
	c.shapes[s.q]++
	c.by.prepared.Add(1)
	return st, nil
}

var (
	_ driver.SessionResetter = (*hotConn)(nil)
	_ driver.Validator       = (*hotConn)(nil)
)

// ResetSession refuses a connection of a file a swap has put away, so the
// pool closes it and opens one of the file in place.
func (c *hotConn) ResetSession(context.Context) error {
	if !c.by.current(c.gen) {
		return driver.ErrBadConn
	}
	return nil
}

// IsValid is whether the connection is of the file in place and in no
// transaction (unended): one that isn't goes back to no pool.
func (c *hotConn) IsValid() bool { return !c.unended && c.by.current(c.gen) }

// ExecContext runs q, from its prepared statement where q is hot, recorded
// where a compaction records the writer's. A refusal for want of memory
// says the database's bound (atBound).
func (c *hotConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	res, err := c.exec(ctx, q, args)
	return res, atBound(err, c.by.bound)
}

func (c *hotConn) exec(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	recordStmt(ctx, q, args, false)
	c.by.ran.Add(1)
	if !isHot(q) {
		return c.innerConn.ExecContext(ctx, q, args)
	}
	s, bound := c.shaped(q, args)
	st, err := c.stmt(ctx, s)
	if err != nil {
		return nil, err
	}
	run, ok := st.(driver.StmtExecContext)
	if !ok {
		return c.innerConn.ExecContext(ctx, q, args)
	}
	return run.ExecContext(ctx, bound)
}

// QueryContext runs the read q, from its prepared statement where q is hot
// and that statement's last rows are closed, recorded where a compaction
// records the writer's. A refusal for want of memory, as the read starts or
// as its rows are read, says the database's bound (atBound).
func (c *hotConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	rows, closed, err := c.query(ctx, q, args)
	if err != nil {
		return nil, atBound(err, c.by.bound)
	}
	return &hotRows{Rows: rows, bound: c.by.bound, closed: closed}, nil
}

// query is q's rows, and what frees its prepared statement as they close
// where it ran from one, else nil.
func (c *hotConn) query(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, func(), error) {
	recordStmt(ctx, q, args, true)
	if !isHot(q) {
		rows, err := c.innerConn.QueryContext(ctx, q, args)
		return rows, nil, err
	}
	s, bound := c.shaped(q, args)
	if c.open[s] {
		rows, err := c.innerConn.QueryContext(ctx, q, args)
		return rows, nil, err
	}
	st, err := c.stmt(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	run, ok := st.(driver.StmtQueryContext)
	if !ok {
		rows, err := c.innerConn.QueryContext(ctx, q, args)
		return rows, nil, err
	}
	rows, err := run.QueryContext(ctx, bound)
	if err != nil {
		return nil, nil, err
	}
	c.open[s] = true
	return rows, func() { delete(c.open, s) }, nil
}

// hotRows is a read's rows as the connection hands them on: a refusal for
// want of memory as a row is read says the database's bound, and a hot
// read's rows free its statement as they close (closed, nil for a read
// that ran from none).
type hotRows struct {
	driver.Rows
	bound  int64
	closed func()
}

// Close closes the rows, and a hot statement may run again.
func (r *hotRows) Close() error {
	err := r.Rows.Close()
	if r.closed != nil {
		r.closed()
	}
	return err
}

// Next is the driver's, a refusal for want of memory said with the bound.
func (r *hotRows) Next(dest []driver.Value) error {
	return atBound(r.Rows.Next(dest), r.bound)
}

// ColumnTypeScanType is the driver's, where it says one.
func (r *hotRows) ColumnTypeScanType(i int) reflect.Type {
	if t, ok := r.Rows.(driver.RowsColumnTypeScanType); ok {
		return t.ColumnTypeScanType(i)
	}
	return reflect.TypeFor[any]()
}

// ColumnTypeDatabaseTypeName is the driver's, where it says one.
func (r *hotRows) ColumnTypeDatabaseTypeName(i int) string {
	if t, ok := r.Rows.(driver.RowsColumnTypeDatabaseTypeName); ok {
		return t.ColumnTypeDatabaseTypeName(i)
	}
	return ""
}

// Close closes the connection's prepared statements, then the connection,
// and counts it closed.
func (c *hotConn) Close() error {
	defer c.by.closed(c.gen)
	var errs []error
	for s, st := range c.stmts {
		errs = append(errs, st.Close())
		delete(c.stmts, s)
	}
	return errors.Join(append(errs, c.innerConn.Close())...)
}
