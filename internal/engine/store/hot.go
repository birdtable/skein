//go:build cgo

package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"sync/atomic"
)

// The hot statements are the few run again and again, with the same text
// and new values each time: the writer's a work piece's two statements, a
// session's row, an event's row; and the reads made for each agent every
// time the fleet is read, its binding, its held notes and its last launch. DuckDB parses, binds and plans a statement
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
	return &hotConn{innerConn: in, by: c, stmts: map[string]driver.Stmt{}, open: map[string]bool{}}, nil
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
	// open is the hot reads whose prepared statement has rows not yet
	// closed: the driver refuses to run a statement again, or close it,
	// before then, so a second read of the same text meanwhile is planned
	// as any other statement is.
	open map[string]bool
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

// ExecContext runs q, from its prepared statement where q is hot.
func (c *hotConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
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
// and that statement's last rows are closed.
func (c *hotConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if !hotTexts[q] || c.open[q] {
		return c.innerConn.QueryContext(ctx, q, args)
	}
	st, err := c.stmt(ctx, q)
	if err != nil {
		return nil, err
	}
	run, ok := st.(driver.StmtQueryContext)
	if !ok {
		return c.innerConn.QueryContext(ctx, q, args)
	}
	rows, err := run.QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	c.open[q] = true
	return &hotRows{Rows: rows, closed: func() { delete(c.open, q) }}, nil
}

// hotRows is a hot read's rows, which free its statement as they close.
type hotRows struct {
	driver.Rows
	closed func()
}

// Close closes the rows, and the statement may run again.
func (r *hotRows) Close() error {
	err := r.Rows.Close()
	r.closed()
	return err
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

// Close closes the connection's prepared statements, then the connection.
func (c *hotConn) Close() error {
	var errs []error
	for q, st := range c.stmts {
		errs = append(errs, st.Close())
		delete(c.stmts, q)
	}
	return errors.Join(append(errs, c.innerConn.Close())...)
}
