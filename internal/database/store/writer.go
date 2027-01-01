//go:build cgo

package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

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
// The intake, history taken in from the files (PutFacts), is a second queue
// below the first: one short job of it runs, alone in its transaction, only
// while no request waits, and after it the intake rests as long as the job
// took, so a request waits behind one short job at most and the intake
// keeps no more than half of one core.
//
// A Writer is a spec.Store, so whatever is handed the Store port writes
// through it. A caller that stops waiting does not take its write back: one
// already queued is committed with the rest. So a caller reads what its
// write set only once the queue answered nil: on any error the writer may
// still be setting it.
type Writer struct {
	s   *Store
	ctx context.Context // the transactions' context: no caller's, so one caller's end ends no one else's write
	in  chan job
	// projects is the registry of projects as last read, kept until a
	// write moves it (projects.go).
	projects keptProjects
	// low is the intake's queue, and intake its one put at a time (PutFacts)
	low    chan job
	intake chan struct{}
	done   chan struct{}
	// mu holds Close out while a write is being queued: a closed queue is
	// never sent to.
	mu     sync.RWMutex
	closed bool
	// commits counts the transactions, for the tests.
	commits atomic.Int64
	// reading, where set, wraps what Backup writes its file from: the tests
	// stop the process inside it.
	reading func(io.Reader) io.Reader
	// announce, where set, is told after each commit what its writes moved
	// (Announce).
	announce atomic.Pointer[func(moved []spec.Moved)]
	// slow, where set, is told each transaction that held the writer past
	// SlowWrite (TellSlow).
	slow atomic.Pointer[func(what string, took time.Duration)]
	// requests and below are what each queue holds and does, for the Engine's
	// account of its jobs (Jobs).
	requests, below *lane
	// compacting, while a compaction runs, stops it (compact.go).
	compacting atomic.Pointer[context.CancelFunc]
	// compactions is what the last compaction did and what one under way
	// is doing, for Jobs.
	compactions compactions
	// begun, where set, runs once a compaction's snapshot is taken and
	// before it is written out; copied, once its copy is made and before
	// its replay: the tests write there.
	begun, copied func()
	// hooks is each session's hook state, kept as its events are written
	// (hookstate.go).
	hooks hookState
	// moves are what each agent's row is worked out from (agent_moves.go).
	moves agentMoves
	// kinds are the events of the kinds a command reads each time, kept as
	// they are written (keptkinds.go).
	kinds kindsState
	// pruned is when the old rows of sent_writes last went (sentwrites.go).
	pruned time.Time
	// copyName is CopyName's, read as the writer starts.
	copyName string
}

var _ spec.Store = (*Writer)(nil)

// A job is one write waiting in a Writer's queue, the table it moves where
// it names one, and where its error goes.
type job struct {
	w write
	// do, where set, is a job run alone by the writer's goroutine, in no
	// transaction: a compaction's two ends (compact.go).
	do    func(ctx context.Context) error
	table string
	what  string         // who queued it (caller), for a slow write line
	by    spec.SentWrite // the message that asked for it, none for a write of the database's own
	err   chan error
	// told, where set, is called once as the job ends, before err is given,
	// whether its caller still waits or not.
	told func(error)
	id   uint64 // its place in its lane's account (jobstate.go)
}

// OpenWriter opens the database at path as Open does and starts its one
// writer; "" is a database in memory, gone at Close.
func OpenWriter(ctx context.Context, path string) (*Writer, error) {
	s, err := Open(ctx, path)
	if err != nil {
		return nil, err
	}
	return start(ctx, s)
}

// OpenFleetWriter opens fleet's own database as OpenFleet does, its live
// tables made where missing, and starts its one writer: the way a role
// writes a fleet's rows, every write made by the writer's goroutine.
func OpenFleetWriter(ctx context.Context, d paths.Dirs, fleet string) (*Writer, error) {
	return OpenFleetWriterOn(ctx, d, fleet, spec.FleetShare())
}

// OpenFleetWriterOn is OpenFleetWriter, the database run on share: the
// Engine's, with machine.toml's [store] share.
func OpenFleetWriterOn(ctx context.Context, d paths.Dirs, fleet string, share spec.DatabaseShare) (*Writer, error) {
	s, err := OpenFleetOn(ctx, d, fleet, share)
	if err != nil {
		return nil, err
	}
	return start(ctx, s)
}

// OpenMachineWriter opens the machine's database as OpenMachine does, its
// live tables made where missing, and starts its one writer: the way the
// machine's rows are written.
func OpenMachineWriter(ctx context.Context, d paths.Dirs) (*Writer, error) {
	return OpenMachineWriterOn(ctx, d, spec.MachineShare())
}

// OpenMachineWriterOn is OpenMachineWriter, the database run on share.
func OpenMachineWriterOn(ctx context.Context, d paths.Dirs, share spec.DatabaseShare) (*Writer, error) {
	m, err := OpenMachineOn(ctx, d, share)
	if err != nil {
		return nil, err
	}
	return start(ctx, &Store{db: m.db, hot: m.hot})
}

// start is the one writer of s, the database's own tables made and its
// goroutine running. It closes s where it can't.
func start(ctx context.Context, s *Store) (*Writer, error) {
	for _, ddl := range []string{sentWrites, sentAnswers} {
		if _, err := s.db.ExecContext(ctx, ddl); err != nil {
			return nil, errors.Join(fmt.Errorf("make the table of sent writes: %w", err), s.Close())
		}
	}
	name, err := nameCopy(ctx, s.db)
	if err != nil {
		return nil, errors.Join(err, s.Close())
	}
	w := newWriter(context.WithoutCancel(ctx), s)
	w.copyName = name
	go w.run()
	return w, nil
}

// newWriter is a Writer on s whose goroutine is not started yet.
func newWriter(ctx context.Context, s *Store) *Writer {
	return &Writer{s: s, ctx: ctx, in: make(chan job, maxBatch), low: make(chan job), intake: make(chan struct{}, 1),
		done:     make(chan struct{}),
		requests: &lane{name: "writer"}, below: &lane{name: "intake"}}
}

// run commits what the queues hold until both are closed and empty: every
// request waiting first, then one job of the intake, once it has rested.
func (w *Writer) run() {
	defer close(w.done)
	in, low := w.in, w.low
	var rested <-chan time.Time // nil while the intake may go on
	for in != nil || low != nil {
		select {
		case j, ok := <-in: // a request goes first whenever one waits
			if !ok {
				in = nil
				continue
			}
			w.commitBatch(w.requests, w.more(j, &in))
			continue
		default:
		}
		ready := low
		if rested != nil {
			ready = nil
		}
		select {
		case j, ok := <-in:
			if !ok {
				in = nil
				continue
			}
			w.commitBatch(w.requests, w.more(j, &in))
		case <-rested:
			rested = nil
		case j, ok := <-ready:
			if !ok {
				low = nil
				continue
			}
			began := time.Now()
			w.commitBatch(w.below, []job{j})
			rested = time.After(time.Since(began))
		}
	}
}

// more is j and every request waiting after it, up to maxBatch; a closed
// queue is set to nil.
func (w *Writer) more(j job, in *chan job) []job {
	batch := []job{j}
	for len(batch) < maxBatch {
		select {
		case j, ok := <-*in:
			if !ok {
				*in = nil
				return batch
			}
			batch = append(batch, j)
		default:
			return batch
		}
	}
	return batch
}

// commitBatch commits batch in one transaction and tells each job its error.
func (w *Writer) commitBatch(l *lane, batch []job) {
	for len(batch) > 0 {
		n := 1
		for n < len(batch) && (batch[n].do == nil) == (batch[0].do == nil) {
			n++
		}
		l.begin(batch[:n], time.Now())
		if batch[0].do != nil {
			w.runAlone(batch[:n])
		} else {
			w.commitWrites(batch[:n])
		}
		l.end(time.Now())
		batch = batch[n:]
	}
}

// runAlone runs each job of its own (do) in turn, in no transaction.
func (w *Writer) runAlone(batch []job) {
	for _, j := range batch {
		began := time.Now()
		err := j.do(w.ctx)
		w.slowWrite([]job{j}, began)
		j.err <- err
	}
}

// commitWrites commits batch, writes only, in one transaction and tells each
// job its error. While a compaction records, each committed write's
// statements are kept in the order they committed.
func (w *Writer) commitWrites(batch []job) {
	marks := make([][]spec.Moved, len(batch))
	ws := marking(batch, marks)
	var rec *recorder
	var logs []txLog
	if w.s.hot != nil {
		rec = w.s.hot.rec.Load()
	}
	if rec != nil {
		logs = make([]txLog, len(ws))
		ws = recording(ws, logs)
	}
	w.commits.Add(1)
	began := time.Now()
	errs := w.s.commit(w.ctx, ws)
	if rec != nil {
		for i := range logs {
			if errs[i] == nil {
				rec.add(&logs[i])
			}
		}
	}
	w.slowWrite(batch, began)
	w.moved(batch, errs, marks)
	for i, j := range batch {
		if j.told != nil {
			j.told(errs[i])
		}
		j.err <- errs[i]
	}
}

// queue hands wr to the writer and waits for its transaction: its error, or
// ctx's when ctx ends first.
func (w *Writer) queue(ctx context.Context, wr write) error { return w.queueTo(ctx, "", wr) }

// queueTo is queue for a write that moves table, which Announce's func is
// told once it has committed; "" names none.
func (w *Writer) queueTo(ctx context.Context, table string, wr write) error {
	return w.queueOn(ctx, w.in, w.requests, table, wr)
}

// queueIntake is queue for a job of the intake: it waits while any request
// does, and runs alone in its transaction.
func (w *Writer) queueIntake(ctx context.Context, wr write) error {
	return w.queueOn(ctx, w.low, w.below, "", wr)
}

// queueOn hands wr to the writer's queue q and waits for its transaction.
func (w *Writer) queueOn(ctx context.Context, q chan job, l *lane, table string, wr write) error {
	sent, _ := spec.SentWriteOf(ctx)
	return w.send(ctx, q, l, job{w: w.once(ctx, wr), table: table, by: sent, what: caller(), err: make(chan error, 1)})
}

// queueTold is queueTo for a write whose end told is called with once, also
// where it is never queued.
func (w *Writer) queueTold(ctx context.Context, table string, wr write, told func(error)) error {
	return w.send(ctx, w.in, w.requests, job{w: w.once(ctx, wr), table: table, what: caller(), err: make(chan error, 1), told: told})
}

// alone hands do to the writer's queue below the requests, to run alone and
// in no transaction once no request waits, and waits for its
// end; what names it in the Engine's account of the writer's jobs. Once
// queued it is waited for even after ctx ends: a job run alone holds what
// its caller then lets go (compact.go), and ends itself on ctx.
func (w *Writer) alone(ctx context.Context, what string, do func(ctx context.Context) error) error {
	return w.send(ctx, w.low, w.below, job{do: do, what: what, err: make(chan error, 1)})
}

// send hands j to the writer's queue q, counted in l, and waits for its
// error.
func (w *Writer) send(ctx context.Context, q chan job, l *lane, j job) error {
	unsent := func(err error) error {
		if j.told != nil {
			j.told(err)
		}
		return err
	}
	if err := ctx.Err(); err != nil {
		return unsent(err)
	}
	j.id = l.enter(time.Now())
	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		l.leave(j.id)
		return unsent(ErrClosed)
	}
	select {
	case q <- j:
	case <-ctx.Done():
		w.mu.RUnlock()
		l.leave(j.id)
		return unsent(ctx.Err())
	}
	w.mu.RUnlock()
	if j.do != nil {
		return <-j.err
	}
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
	if stop := w.compacting.Load(); stop != nil {
		(*stop)() // a compaction under way gives up, its file left as it was
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	close(w.in)
	close(w.low)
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
	if err := w.queue(ctx, appendWrite(line, &h)); err != nil {
		return spec.Head{}, err
	}
	return h, nil
}

// LedgerAfter reads the database directly, as Store's does.
func (w *Writer) LedgerAfter(ctx context.Context, machine string, after uint64, out io.Writer) error {
	return errors.Join(w.s.LedgerAfter(ctx, machine, after, out), w.letGo(ctx))
}

// LedgerPicked reads the database directly, as Store's does.
func (w *Writer) LedgerPicked(ctx context.Context, machine string, pick spec.LedgerPick, out io.Writer) error {
	return w.s.LedgerPicked(ctx, machine, pick, out)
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
	if err := w.queue(ctx, tombstoneWrite(line, &h)); err != nil {
		return spec.Head{}, err
	}
	return h, nil
}
