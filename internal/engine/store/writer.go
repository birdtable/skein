//go:build cgo

package store

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrClosed is a write handed to a Writer after its Close.
var ErrClosed = errors.New("the store's writer is closed")

// maxBatch is the most writes one transaction of a Writer takes.
const maxBatch = 256

// A Writer is the one writer of a database: it opens the database, and
// every write goes through it, made by one goroutine in small transactions
// (group commit). A write waits in its queue while the transaction before it
// commits, and the next transaction takes every write then waiting, up to
// maxBatch, so writers at once share one commit and none waits on a timer.
// A write that fails fails alone (commit). Reads go to the database
// directly and see what has committed.
//
// A Writer is a spec.Store, so whatever is handed the Store port writes
// through it. A caller that stops waiting does not take its write back: one
// already queued is committed with the rest.
type Writer struct {
	s    *Store
	ctx  context.Context // the transactions' context: no caller's, so one caller's end ends no one else's write
	in   chan job
	done chan struct{}
	// mu holds Close out while a write is being queued: a closed queue is
	// never sent to.
	mu     sync.RWMutex
	closed bool
	// commits counts the transactions, for the tests.
	commits atomic.Int64
	// reading, where set, wraps what Backup writes its file from: the tests
	// stop the process inside it.
	reading func(io.Reader) io.Reader
	// announce, where set, is told after each commit the tables its writes
	// that named one moved (Announce).
	announce atomic.Pointer[func(tables []string)]
	// starts, where set, is what a session's start makes of its agent's
	// binding as its event is taken in (BindStarts).
	starts atomic.Pointer[StartBinder]
}

var _ spec.Store = (*Writer)(nil)

// A job is one write waiting in a Writer's queue, the table it moves where
// it names one, and where its error goes.
type job struct {
	w     write
	table string
	err   chan error
}

// OpenWriter opens the database at path as Open does and starts its one
// writer; "" is a database in memory, gone at Close.
func OpenWriter(ctx context.Context, path string) (*Writer, error) {
	s, err := Open(ctx, path)
	if err != nil {
		return nil, err
	}
	return start(ctx, s), nil
}

// OpenFleetWriter opens fleet's own database as OpenFleet does, its live
// tables made where missing, and starts its one writer: the way a role
// writes a fleet's rows, every write made by the writer's goroutine.
func OpenFleetWriter(ctx context.Context, d paths.Dirs, fleet string) (*Writer, error) {
	s, err := OpenFleet(ctx, d, fleet)
	if err != nil {
		return nil, err
	}
	return start(ctx, s), nil
}

// OpenMachineWriter opens the machine's database as OpenMachine does, its
// live tables made where missing, and starts its one writer: the way the
// machine's rows are written.
func OpenMachineWriter(ctx context.Context, d paths.Dirs) (*Writer, error) {
	m, err := OpenMachine(ctx, d)
	if err != nil {
		return nil, err
	}
	return start(ctx, &Store{db: m.db}), nil
}

// start is the one writer of s, its goroutine running.
func start(ctx context.Context, s *Store) *Writer {
	w := newWriter(context.WithoutCancel(ctx), s)
	go w.run()
	return w
}

// newWriter is a Writer on s whose goroutine is not started yet.
func newWriter(ctx context.Context, s *Store) *Writer {
	return &Writer{s: s, ctx: ctx, in: make(chan job, maxBatch), done: make(chan struct{})}
}

// run commits what the queue holds until it is closed and empty.
func (w *Writer) run() {
	defer close(w.done)
	for j := range w.in {
		batch := []job{j}
	more:
		for len(batch) < maxBatch {
			select {
			case j, ok := <-w.in:
				if !ok {
					break more
				}
				batch = append(batch, j)
			default:
				break more
			}
		}
		ws := make([]write, len(batch))
		for i, j := range batch {
			ws[i] = j.w
		}
		w.commits.Add(1)
		errs := w.s.commit(w.ctx, ws)
		w.moved(batch, errs)
		for i, err := range errs {
			batch[i].err <- err
		}
	}
}

// queue hands wr to the writer and waits for its transaction: its error, or
// ctx's when ctx ends first.
func (w *Writer) queue(ctx context.Context, wr write) error { return w.queueTo(ctx, "", wr) }

// queueTo is queue for a write that moves table, which Announce's func is
// told once it has committed; "" names none.
func (w *Writer) queueTo(ctx context.Context, table string, wr write) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	j := job{w: wr, table: table, err: make(chan error, 1)}
	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return ErrClosed
	}
	select {
	case w.in <- j:
	case <-ctx.Done():
		w.mu.RUnlock()
		return ctx.Err()
	}
	w.mu.RUnlock()
	select {
	case err := <-j.err:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close commits what the queue holds, stops the writer and closes the
// database. A write after it is ErrClosed.
func (w *Writer) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	close(w.in)
	w.mu.Unlock()
	<-w.done
	return w.s.Close()
}

// Put is Store's Put, made by the writer.
func (w *Writer) Put(ctx context.Context, facts []spec.Fact, source, cursor string) error {
	return w.queue(ctx, putWrite(facts, source, cursor))
}

// Claim is Store's Claim, made by the writer.
func (w *Writer) Claim(ctx context.Context, entity, field, value, source string, confidence spec.Confidence) error {
	return w.queue(ctx, claimWrite(entity, field, value, source, confidence))
}

// Query reads the database directly.
func (w *Writer) Query(ctx context.Context, view string, filter map[string]string, page spec.Page) (spec.Rows, error) {
	return w.s.Query(ctx, view, filter, page)
}

// Head reads the database directly.
func (w *Writer) Head(ctx context.Context, machine string) (spec.Head, error) {
	return w.s.Head(ctx, machine)
}

// Append is Store's Append, made by the writer: the line's head is read
// and its row written in one of the writer's transactions.
func (w *Writer) Append(ctx context.Context, line []byte) (spec.Head, error) {
	var h spec.Head
	err := w.queue(ctx, appendWrite(line, &h))
	return h, err
}

// LedgerAfter reads the database directly, as Store's does.
func (w *Writer) LedgerAfter(ctx context.Context, machine string, after uint64, out io.Writer) error {
	return w.s.LedgerAfter(ctx, machine, after, out)
}

// LedgerLines reads the database directly, as Store's does.
func (w *Writer) LedgerLines(ctx context.Context, machine string, out io.Writer) error {
	return w.s.LedgerLines(ctx, machine, out)
}

// Subscribe is the Store's: not built yet.
func (w *Writer) Subscribe(ctx context.Context, filter map[string]string, cursor string) (<-chan spec.Fact, error) {
	return w.s.Subscribe(ctx, filter, cursor)
}

// Replicate is the Store's: not built yet.
func (w *Writer) Replicate(ctx context.Context, from, cursor string) (string, error) {
	return w.s.Replicate(ctx, from, cursor)
}

// Tombstone is Store's Tombstone, made by the writer: the piece removed,
// its row and its ledger line in one of the writer's transactions.
func (w *Writer) Tombstone(ctx context.Context, line []byte) (spec.Head, error) {
	var h spec.Head
	err := w.queue(ctx, tombstoneWrite(line, &h))
	return h, err
}
