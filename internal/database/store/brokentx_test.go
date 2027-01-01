//go:build cgo

package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// errCut is a BEGIN, a COMMIT or a ROLLBACK that failed.
var errCut = errors.New("the statement was cut off")

// cutConnector opens the driver's connections, and the first one's
// statement named by cut fails with DuckDB's transaction left as it was.
type cutConnector struct {
	driver.Connector
	cut    string
	opened atomic.Int64
}

func (c *cutConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	in, ok := conn.(innerConn)
	if err != nil || !ok {
		return conn, err
	}
	if c.opened.Add(1) > 1 {
		return conn, nil
	}
	return &cutConn{innerConn: in, cut: c.cut}, nil
}

type cutConn struct {
	innerConn
	cut string
}

// PrepareContext prepares a BEGIN or a COMMIT, which run prepared.
func (c *cutConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	st, err := c.innerConn.PrepareContext(ctx, q)
	if err != nil || !strings.HasPrefix(q, c.cut) {
		return st, err
	}
	return cutStmt{Stmt: st, runs: c.cut == "BEGIN"}, nil
}

// ExecContext runs a ROLLBACK, which runs by its text.
func (c *cutConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if strings.HasPrefix(q, c.cut) {
		return nil, errCut
	}
	return c.innerConn.ExecContext(ctx, q, args)
}

// cutStmt is a prepared statement that fails, once it has run where runs is
// set: a BEGIN cut off as DuckDB has opened the transaction.
type cutStmt struct {
	driver.Stmt
	runs bool
}

func (s cutStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if run, ok := s.Stmt.(driver.StmtExecContext); ok && s.runs {
		if _, err := run.ExecContext(ctx, args); err != nil {
			return nil, err
		}
	}
	return nil, errCut
}

// A connection whose BEGIN, COMMIT or ROLLBACK failed goes back to no pool:
// DuckDB's transaction may still be open on it, and the next caller's
// statements would run in it. The next caller gets another connection.
//
// What it costs when this fails: one caller that gives up leaves the
// fleet's database refusing whoever gets its connection, "Current
// transaction is aborted", for minutes, and its agents' tool calls with it.
func TestAConnectionWhoseTransactionDidNotEndIsNotHandedOutAgain(t *testing.T) {
	t.Parallel()
	for _, cut := range []string{"BEGIN", "COMMIT", "ROLLBACK"} {
		t.Run(cut, func(t *testing.T) {
			t.Parallel()
			db, hot, err := connectHot(t.Context(), "", spec.FleetShare())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			by := &cutConnector{Connector: hot.inner, cut: cut}
			hot.inner = by
			db.SetMaxOpenConns(1)

			tx, err := db.BeginTx(t.Context(), nil)
			switch cut {
			case "COMMIT":
				if err == nil {
					err = tx.Commit()
				}
			case "ROLLBACK":
				if err == nil {
					err = tx.Rollback()
				}
			}
			if !errors.Is(err, errCut) {
				t.Fatalf("the %s: %v, want it to fail", cut, err)
			}
			next, err := db.BeginTx(t.Context(), nil)
			if err != nil {
				t.Fatalf("the next caller's transaction after a failed %s: %v", cut, err)
			}
			if err := next.Commit(); err != nil {
				t.Errorf("the next caller's commit after a failed %s: %v", cut, err)
			}
			if got := by.opened.Load(); got != 2 {
				t.Errorf("%d connections opened after a failed %s, want 2: the failed one's and the next caller's", got, cut)
			}
			hot.mu.Lock()
			defer hot.mu.Unlock()
			if got := hot.open[hot.gen]; got != 1 {
				t.Errorf("%d connections counted open after a failed %s, want 1: a swap waits for each", got, cut)
			}
		})
	}
}

// givesUp is a caller that gives up at the left-th look at whether it has.
type givesUp struct {
	context.Context
	cancel context.CancelFunc
	left   atomic.Int64
}

func (g *givesUp) Err() error {
	err := g.Context.Err()
	if g.left.Add(-1) == 0 {
		g.cancel()
	}
	return err
}

// lastLook is the driver's last look at a caller's context before its BEGIN
// runs, on a connection that has the BEGIN prepared. The interrupt then races the statement, and now and then lands once
// DuckDB has opened the transaction: about once in 1,000 tries.
const lastLook = 4

// The same by the way it happens: callers that give up as their BEGIN runs,
// whose interrupt the driver answers with an error and a connection it takes
// for a free one. Each is followed by a caller that must be served.
func TestACallerThatGivesUpInItsBeginLeavesTheNextOneServed(t *testing.T) {
	t.Parallel()
	db, _, err := connectHot(t.Context(), "", spec.FleetShare())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	cut := 0
	for i := range 2000 {
		// one cut off leaves a new connection, which this has prepare its BEGIN
		if tx, err := db.BeginTx(t.Context(), nil); err != nil {
			t.Fatal(err)
		} else if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		g := &givesUp{Context: ctx, cancel: cancel}
		g.left.Store(lastLook)
		tx, berr := db.BeginTx(g, nil)
		if berr != nil {
			cut++
		} else if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Fatalf("try %d: the rollback: %v", i, err)
		}
		cancel()
		var n int
		if err := db.QueryRowContext(t.Context(), "SELECT 1").Scan(&n); err != nil {
			t.Fatalf("try %d: the next caller after a BEGIN that ended on %v: %v", i, berr, err)
		}
	}
	t.Logf("%d of 2000 callers were cut off in their BEGIN", cut)
}
