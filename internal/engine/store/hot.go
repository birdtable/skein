//go:build cgo

package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"sync/atomic"
	"time"
)

// The hot statements are the few the writer runs again and again, with
// the same text and new values each time: a work piece's two statements, a
// session's row, an event's row. DuckDB parses, binds and plans a statement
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
// each.
type preparing struct {
	driver.Connector
	// prepared and reused count, over every connection, the hot statements
	// prepared and the runs that reused one, and ran every statement run
	// without rows: the tests read them.
	prepared, reused, ran atomic.Int64
	// slow, where set, is told each statement that ran longer than after
	// (TellSlowStatements); after is SlowWrite, a test's own where it sets one.
	slow  atomic.Pointer[func(stmt string, took time.Duration)]
	after atomic.Int64
}

// Connect opens a connection of the connector it wraps, its hot statements
// prepared as they first run. A connection that can't run a prepared
// statement by its own methods is handed back as it is.
func (c *preparing) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	in, ok := conn.(innerConn)
	if !ok {
		return conn, nil
	}
	return &hotConn{innerConn: in, by: c, stmts: map[string]driver.Stmt{}}, nil
}

// Close closes the connector it wraps, which database/sql does as the
// database closes.
func (c *preparing) Close() error {
	if cl, ok := c.Connector.(io.Closer); ok {
		return cl.Close()
	}
	return nil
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
	stmts map[string]driver.Stmt
}

// ExecContext runs q, from its prepared statement where q is hot.
func (c *hotConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.by.ran.Add(1)
	defer c.by.timed(q, time.Now())
	if !hotTexts[q] {
		return c.innerConn.ExecContext(ctx, q, args)
	}
	st, ok := c.stmts[q]
	if ok {
		c.by.reused.Add(1)
	} else {
		var err error
		if st, err = c.PrepareContext(ctx, q); err != nil {
			return nil, err
		}
		c.stmts[q] = st
		c.by.prepared.Add(1)
	}
	run, ok := st.(driver.StmtExecContext)
	if !ok {
		return c.innerConn.ExecContext(ctx, q, args)
	}
	return run.ExecContext(ctx, args)
}

// QueryContext runs q as the driver does, timed: DuckDB has run the whole
// query when it answers, so the time is the query's.
func (c *hotConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	defer c.by.timed(q, time.Now())
	return c.innerConn.QueryContext(ctx, q, args)
}

// Close closes the connection's prepared statements, then the connection.
func (c *hotConn) Close() error {
	var errs []error
	for q, st := range c.stmts {
		errs = append(errs, st.Close())
		delete(c.stmts, q)
	}
	return errors.Join(append(errs, c.innerConn.Close())...)
}
