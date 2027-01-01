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
// each time, as before.
//
// The prepared statements are the connection's own: database/sql hands a
// connection to one goroutine at a time, so none is shared across the
// writer's goroutines, and each is closed when its connection closes. The
// writer's transactions run on whichever connection the pool gives, so each
// connection the pool opens prepares its own.

// hotTexts is the statements marked hot. hot writes it while the package's
// variables are made, before any connection opens, and nothing writes it
// after.
var hotTexts = map[string]bool{} //nolint:gochecknoglobals // filled once as the package starts, read only after

// hot marks q a hot statement and is q.
func hot(q string) string {
	hotTexts[q] = true
	return q
}

// preparing is a connector whose connections prepare the hot statements once
// each. It also lets a compaction put a fresh file in the database's place
// under the same *sql.DB (swap.go), and record the writer's statements
// while the copy is made (record.go).
type preparing struct {
	// path is the database's file, absolute, "" for one in memory.
	path string
	// mu holds inner, gen, open and swapping.
	mu sync.Mutex
	// inner is the driver's connector of the file now in place, and gen its
	// generation: a swap raises it, and a connection of an older one is
	// never handed out again.
	inner driver.Connector
	gen   uint64
	// open counts the connections of each generation not yet closed.
	open map[uint64]int
	// swapping, while a swap runs, is closed as it ends: a connection asked
	// for meanwhile waits for it.
	swapping chan struct{}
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

// Driver is the driver of the connector it wraps.
func (c *preparing) Driver() driver.Driver {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inner.Driver()
}

// Connect opens a connection of the connector it wraps, its hot statements
// prepared as they first run; while a swap runs, it waits for its end. A
// connection that can't run a prepared statement by its own methods is
// handed back as it is.
func (c *preparing) Connect(ctx context.Context) (driver.Conn, error) {
	c.mu.Lock()
	for c.swapping != nil {
		ch := c.swapping
		c.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		c.mu.Lock()
	}
	inner, gen := c.inner, c.gen
	if inner == nil {
		c.mu.Unlock()
		return nil, errReopen
	}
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
	return &hotConn{innerConn: in, by: c, gen: gen, stmts: map[string]driver.Stmt{}, open: map[string]bool{}}, nil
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
// database closes.
func (c *preparing) Close() error {
	c.mu.Lock()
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
	stmts map[string]driver.Stmt
	// open is the hot reads whose prepared statement has rows not yet
	// closed: the driver refuses to run a statement again, or close it,
	// before then, so a second read of the same text meanwhile is planned
	// as any other statement is.
	open map[string]bool
	// unended is that a BEGIN, a COMMIT or a ROLLBACK failed on it, so
	// DuckDB's transaction may still be open, though the driver takes the
	// connection for a free one: a BEGIN whose caller gives up as it runs is
	// interrupted once the transaction is open. It then goes back to no pool.
	unended bool
}

// BeginTx is the driver's, a failure marking the connection unended.
func (c *hotConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.innerConn.BeginTx(ctx, opts)
	if err != nil {
		c.unended = true
		return nil, err
	}
	return hotTx{tx, c}, nil
}

// hotTx is the driver's transaction, an end that fails marking its
// connection unended.
type hotTx struct {
	driver.Tx
	on *hotConn
}

// Commit is the driver's.
func (t hotTx) Commit() error { return t.on.ended(t.Tx.Commit()) }

// Rollback is the driver's.
func (t hotTx) Rollback() error { return t.on.ended(t.Tx.Rollback()) }

// ended is err, how a transaction's end went.
func (c *hotConn) ended(err error) error {
	if err != nil {
		c.unended = true
	}
	return err
}

// stmt is the connection's prepared statement of the hot statement q,
// prepared the first time q runs.
func (c *hotConn) stmt(ctx context.Context, q string) (driver.Stmt, error) {
	if st, ok := c.stmts[q]; ok {
		c.by.reused.Add(1)
		return st, nil
	}
	st, err := c.PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	c.stmts[q] = st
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
	if !hotTexts[q] {
		return c.innerConn.ExecContext(ctx, q, args)
	}
	st, err := c.stmt(ctx, q)
	if err != nil {
		return nil, err
	}
	run, ok := st.(driver.StmtExecContext)
	if !ok {
		return c.innerConn.ExecContext(ctx, q, args)
	}
	return run.ExecContext(ctx, args)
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
	if !hotTexts[q] || c.open[q] {
		rows, err := c.innerConn.QueryContext(ctx, q, args)
		return rows, nil, err
	}
	st, err := c.stmt(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	run, ok := st.(driver.StmtQueryContext)
	if !ok {
		rows, err := c.innerConn.QueryContext(ctx, q, args)
		return rows, nil, err
	}
	rows, err := run.QueryContext(ctx, args)
	if err != nil {
		return nil, nil, err
	}
	c.open[q] = true
	return rows, func() { delete(c.open, q) }, nil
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
	for q, st := range c.stmts {
		errs = append(errs, st.Close())
		delete(c.stmts, q)
	}
	return errors.Join(append(errs, c.innerConn.Close())...)
}
