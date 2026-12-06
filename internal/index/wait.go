package index

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// A read is one read's connection and where its time went: opening the
// index, waiting for a connection from the read pool, and the query. A
// read whose deadline passes says which, with the pool as the read found
// it, so a read that waits under load names what it waited on.
type read struct {
	x      *Index
	ctx    context.Context
	cancel context.CancelFunc
	conn   *sql.Conn

	start, asked, got time.Time
	// pool is the read pool as the read asked it for a connection.
	pool sql.DBStats
}

// count is Index.count, and for a read whose deadline passed, where it
// spent the time.
func (rd *read) count(err error) error {
	err = rd.x.count(err)
	if err == nil || rd.ctx == nil || rd.ctx.Err() == nil {
		return err
	}
	return fmt.Errorf("%w (%s)", err, rd.waits(time.Now()))
}

// waits is where the read's time went, by now.
func (rd *read) waits(now time.Time) string {
	s := fmt.Sprintf("the read's %v deadline passed: %v opening the index before it began", rd.x.readTimeout(), rd.asked.Sub(rd.start).Round(time.Millisecond))
	waitFor := fmt.Sprintf("one of %d read connections, %d in use and %d idle when asked, %d waits before it", rd.pool.MaxOpenConnections, rd.pool.InUse, rd.pool.Idle, rd.pool.WaitCount)
	if rd.got.IsZero() {
		return s + fmt.Sprintf(", %v waiting for %s, and none came", now.Sub(rd.asked).Round(time.Millisecond), waitFor)
	}
	return s + fmt.Sprintf(", %v waiting for %s, %v in the query", rd.got.Sub(rd.asked).Round(time.Millisecond), waitFor, now.Sub(rd.got).Round(time.Millisecond))
}

// close gives the connection back to the pool and ends the read's context.
func (rd *read) close() {
	if rd.conn != nil {
		_ = rd.conn.Close()
	}
	if rd.cancel != nil {
		rd.cancel()
	}
}
