//go:build cgo

package store

// The writer's statements, recorded while a compaction copies the file: a
// copy is read from one snapshot while the writer goes on, and what the
// writer committed after that snapshot is run again on the copy before it
// takes the file's place. Only the writer's own transactions are recorded,
// each one's statements kept only once it commits, so a write that failed
// and was rolled back leaves nothing to run again.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"slices"
	"sync"
)

// A recorded is one statement the writer ran: its text, its values and whether
// it was run for rows (a RETURNING write).
type recorded struct {
	q     string
	args  []driver.NamedValue
	query bool
}

// txLogKey is the context key of the statements one of the writer's writes
// ran, while a compaction records them.
type txLogKey struct{}

// A txLog is the statements one write ran in its transaction.
type txLog struct{ stmts []recorded }

// recordStmt adds q to the statements of the write ctx is the context of, where
// a compaction records them; anywhere else it does nothing.
func recordStmt(ctx context.Context, q string, args []driver.NamedValue, query bool) {
	l, ok := ctx.Value(txLogKey{}).(*txLog)
	if !ok {
		return
	}
	held := make([]driver.NamedValue, len(args))
	for i, a := range args {
		if b, ok := a.Value.([]byte); ok {
			a.Value = slices.Clone(b)
		}
		held[i] = a
	}
	l.stmts = append(l.stmts, recorded{q: q, args: held, query: query})
}

// A recorder keeps the statements of the writer's committed writes in the
// order they committed, up to max of them; past max it keeps none and says
// so, since a replay that long would hold the writer past its line.
type recorder struct {
	mu    sync.Mutex
	max   int
	stmts []recorded
	over  bool
}

// add keeps a committed write's statements.
func (r *recorder) add(l *txLog) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return
	}
	if len(r.stmts)+len(l.stmts) > r.max {
		r.over, r.stmts = true, nil
		return
	}
	r.stmts = append(r.stmts, l.stmts...)
}

// take is the statements kept, and whether more came than max.
func (r *recorder) take() ([]recorded, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stmts, r.over
}

// recording is ws, each write's statements recorded into logs, its i-th
// write's into logs[i], started again each time the write runs, so a write
// the commit runs a second time on its own keeps only that run's.
func recording(ws []write, logs []txLog) []write {
	out := make([]write, len(ws))
	for i, w := range ws {
		out[i] = func(ctx context.Context, tx *sql.Tx) error {
			logs[i] = txLog{}
			return w(context.WithValue(ctx, txLogKey{}, &logs[i]), tx)
		}
	}
	return out
}
