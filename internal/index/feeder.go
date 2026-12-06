package index

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// A Feeder is the index as its feeders' store: Resume is where the
// index stopped reading a file, Note queues what a feeder read since, with
// no I/O, and Flush writes the queue in one Round. The transcript cache
// knows no transaction. A note waits at most FlushAfter for an owner's
// Flush, so an owner that reads a project at a time (the view) still
// writes one round for a burst of reads; Close flushes the rest.
//
// A note moves its file from where the index holds it, read inside the
// round, never from where a Resume once read it: another process may have
// moved the file since, and a parser with no state read it from 0. So
// every fact a note carries before that point is written again, and each
// statement keeps its row as it was.
//
// A file whose note it refused is Refused once, so its feeder reads it
// again from where the index holds it; refused again there, it is left
// there for the next process, and not told again.
//
// It fails open: a file whose position can't be read is parsed from
// its start, and a round the lock kept out leaves its notes for the next
// round, or the next process to parse again. Each is counted in Health.
type Feeder struct {
	x      *Index
	flush  sync.Mutex // one Flush at a time: a Flush returns with what it found written or queued again
	mu     sync.Mutex
	notes  map[fileKey]*note
	sweeps []sweep
	timer  *time.Timer
	closed bool
	after  time.Duration // FlushAfter when the feeder was made
	budget Budget        // FlushBudget when the feeder was made
	// refused is where the index held each file when a note of it was last
	// refused, and told the files whose feeder Refused has not yet said so
	refused map[fileKey]int64
	told    map[fileKey]bool
}

// What a round did with a note.
type outcome struct {
	kind int
	at   int64 // where the index held the file
	rest *note // what a cut note left for the next round
}

const (
	pending = iota // moved by no round: noted again
	written        // or as far already
	cut            // written in part, to fit the round's budget
	refused        // by the index, and counted by Advance
	behind         // from past where the index held it
)

type note struct {
	id       FileID
	path     string
	from, to int64
	state    []byte
	f        fact.Facts
}

type sweep struct {
	seen  []FileID
	under []string
	at    time.Time
}

// FlushAfter is how long a note waits for its round, and FlushBudget what
// the round its timer starts may write past its first file: a view's tick.
// A feeder takes both when it is made, so a test can set its own feeder's
// without changing another's.
var (
	FlushAfter  = 500 * time.Millisecond
	FlushBudget = Budget{Bytes: 256 << 20}
)

// errBehind is a note that starts past where the index holds its file:
// what lies between was never written, and the note is refused, so the
// file is not counted read where it was not.
var errBehind = errors.New("a note starts past where the index holds its file")

// Feeder is x's one feeder.
func (x *Index) Feeder() *Feeder {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.feeder == nil {
		x.feeder = &Feeder{x: x, notes: map[fileKey]*note{}, refused: map[fileKey]int64{}, told: map[fileKey]bool{},
			after: FlushAfter, budget: FlushBudget}
	}
	return x.feeder
}

// Resume is where the index stopped reading the file, the parser's state
// there and what its rows hold before it, false when it holds no state to
// go on from. A note still queued is nothing to go on from: its facts are
// no rows yet, so the file is read from its start. A read of the
// index that fails is its error, never nothing held: the caller says the
// file is unread, and reads nothing again from its start.
func (f *Feeder) Resume(ctx context.Context, id FileID) (fact.Held, bool, error) {
	f.mu.Lock()
	_, queued := f.notes[fileKey{id.Dev, id.Ino}]
	f.mu.Unlock()
	if queued {
		return fact.Held{}, false, nil
	}
	pos, ok, err := f.x.Read().Resume(ctx, id)
	if err != nil {
		return fact.Held{}, false, err
	}
	if !ok {
		return fact.Held{}, false, nil
	}
	return fact.Held{State: pos.State, Offset: pos.Offset, Past: pos.Past}, true, nil
}

// Refused is whether a note of the file was refused since the last time
// Refused said so: its feeder's position is past what the index holds,
// and it reads the file again from Resume.
func (f *Feeder) Refused(id FileID) bool {
	k := fileKey{id.Dev, id.Ino}
	f.mu.Lock()
	defer f.mu.Unlock()
	told := f.told[k]
	delete(f.told, k)
	return told
}

// Note queues what a feeder read of the file at path, from from to to: the
// facts, and the parser's state at to, nil for none. A file noted twice
// before its round is one note, from the first from, with every fact.
func (f *Feeder) Note(id FileID, path string, from, to int64, state []byte, facts fact.Facts) {
	k := fileKey{id.Dev, id.Ino}
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.notes[k]
	if !ok {
		n = &note{from: from}
		f.notes[k] = n
	}
	n.id, n.path, n.to, n.state = id, path, to, state
	n.f = merge(n.f, facts)
	f.arm()
}

// Sweep queues the sweep with the next round's notes: every live source
// under the folders that is not in seen, which a walk of them listed
// whole, is one Claude swept. It starts no round of its own, so a reader
// with nothing new to write writes nothing; a later sweep of the same
// folders replaces it.
func (f *Feeder) Sweep(seen []FileID, under []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sweeps = slices.DeleteFunc(f.sweeps, func(t sweep) bool { return slices.Equal(t.under, under) })
	f.sweeps = append(f.sweeps, sweep{seen, under, f.x.now()})
}

// arm starts the timer that flushes a note no owner flushed. The caller
// holds f.mu.
func (f *Feeder) arm() {
	if f.timer == nil && !f.closed && len(f.notes) > 0 {
		f.timer = time.AfterFunc(f.after, func() { _, _ = f.Flush(context.Background(), f.budget) })
	}
}

// Flush writes the queue in one Round, as much of it as b leaves room for
// past the first file; the rest waits for the next. A note that starts
// past where the index holds its file is refused and counted, and one the
// index refuses is dropped and counted; neither stops another. A round
// that fails, or that the lock kept out, keeps every note for the next,
// and the timer is armed again.
func (f *Feeder) Flush(ctx context.Context, b Budget) (Written, error) {
	f.flush.Lock()
	defer f.flush.Unlock()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return Written{}, nil // its index is closed: what is held is parsed again by the next process
	}
	notes, sweeps := f.notes, f.sweeps
	f.notes, f.sweeps = map[fileKey]*note{}, nil
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.mu.Unlock()
	if len(notes) == 0 {
		f.mu.Lock()
		f.requeue(sweeps) // a sweep waits for a round with notes
		f.mu.Unlock()
		return Written{}, nil
	}
	keys := slices.SortedFunc(maps.Keys(notes), func(a, b fileKey) int {
		return cmp.Or(cmp.Compare(a.dev, b.dev), cmp.Compare(a.ino, b.ino))
	})
	out := map[fileKey]outcome{}
	w, err := f.x.Round(ctx, b, func(tx Tx) error {
		for _, s := range sweeps {
			if err := tx.Sweep(s.seen, s.under, s.at); err != nil {
				return err
			}
		}
		return f.write(tx, keys, notes, out)
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, n := range notes {
		o := out[k]
		if err == nil && o.kind == cut {
			n, o.kind = o.rest, pending // the rest noted again
			delete(f.refused, k)
		}
		switch {
		case err != nil || o.kind == pending:
			// written by no round: noted again, under any note since
			if later, ok := f.notes[k]; ok {
				n.to, n.state, n.f = later.to, later.state, merge(n.f, later.f)
			}
			f.notes[k] = n
		case o.kind == written:
			delete(f.refused, k)
		default:
			f.refuse(k, n, o)
		}
	}
	if err != nil {
		f.requeue(sweeps)
	}
	f.arm()
	return w, err
}

// refuse drops a note the round refused, and any note of the file since,
// which starts past it too, and tells its feeder, unless the index
// refused one there already: then the file waits there for the next
// process. The caller holds f.mu.
func (f *Feeder) refuse(k fileKey, n *note, o outcome) {
	if at, ok := f.refused[k]; ok && at == o.at {
		return
	}
	if o.kind == behind {
		_ = f.x.count(fmt.Errorf("%w: %s from %d, held at %d", errBehind, n.path, n.from, o.at))
	}
	f.refused[k], f.told[k] = o.at, true
	delete(f.notes, k)
}

// write moves each note's file in keys' order, while the round's budget
// lasts past the first, and says in out what it did with each. A note
// longer than what is left of a budget is written to the last line inside
// it with no state, and the rest waits for the next round; one with no
// line inside waits whole, unless it is the round's first.
func (f *Feeder) write(tx Tx, keys []fileKey, notes map[fileKey]*note, out map[fileKey]outcome) error {
	for i, k := range keys {
		if i > 0 && tx.Budget().Spent() {
			return nil
		}
		n := notes[k]
		at, err := tx.At(n.id)
		if err != nil {
			return err
		}
		switch {
		case n.from > at:
			out[k] = outcome{kind: behind, at: at}
			continue
		case at >= n.to && at > 0:
			out[k] = outcome{kind: written, at: at} // another process went as far
			continue
		}
		m := cutAt(n.f, at, n.to, tx.Budget().Bytes)
		if m < 0 && i > 0 {
			return nil // fits no part of what is left: it waits, as the rest
		}
		if m > 0 {
			first, rest := n.f.Cut(m)
			err = tx.Advance(n.id, n.path, Position{Offset: at}, m, nil, first)
			if err == nil {
				out[k] = outcome{kind: cut, at: at, rest: &note{id: n.id, path: n.path, from: m, to: n.to, state: n.state, f: rest}}
				continue
			}
		} else {
			err = tx.Advance(n.id, n.path, Position{Offset: at}, n.to, n.state, n.f)
		}
		switch {
		case err == nil:
			out[k] = outcome{kind: written, at: at}
		case errors.Is(err, ErrRaced):
			// moved by no round: noted again
		case errors.Is(err, ErrLocked), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return err
		default:
			out[k] = outcome{kind: refused, at: at} // counted by Advance
		}
	}
	return nil
}

// cutAt is where a note from at to to is cut to fit left bytes of a
// round: the last line a fact names inside them, past at. It is 0 when
// the note fits or the round has no bound, and -1 when no line falls
// inside.
func cutAt(f fact.Facts, at, to, left int64) int64 {
	if left <= 0 || to-at <= left {
		return 0
	}
	m := int64(-1)
	for _, o := range f.Lines() {
		if o > at && o <= at+left && o > m {
			m = o
		}
	}
	return m
}

// close writes what f holds, a round of its budget at a time so another
// process takes the lock between them, until nothing is held or a round
// writes nothing, and stops its timer for good. What a round could
// not write is parsed again by the next process.
func (f *Feeder) close() {
	for {
		w, err := f.Flush(context.Background(), f.budget)
		f.mu.Lock()
		held := len(f.notes)
		f.mu.Unlock()
		if err != nil || held == 0 || len(w.Advanced) == 0 {
			break
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
}

// requeue puts back sweeps no round ran, behind any of the same folders
// queued since. The caller holds f.mu.
func (f *Feeder) requeue(sweeps []sweep) {
	for _, s := range sweeps {
		if !slices.ContainsFunc(f.sweeps, func(t sweep) bool { return slices.Equal(t.under, s.under) }) {
			f.sweeps = append(f.sweeps, s)
		}
	}
}

// merge is a's facts and then b's.
func merge(a, b fact.Facts) fact.Facts {
	return fact.Facts{
		Sessions: append(a.Sessions, b.Sessions...), Totals: append(a.Totals, b.Totals...), Prompts: append(a.Prompts, b.Prompts...),
		Calls: append(a.Calls, b.Calls...), Actions: append(a.Actions, b.Actions...), Messages: append(a.Messages, b.Messages...),
		Events: append(a.Events, b.Events...), Compactions: append(a.Compactions, b.Compactions...), Failures: append(a.Failures, b.Failures...),
		Work: append(a.Work, b.Work...), Outcomes: append(a.Outcomes, b.Outcomes...), Commits: append(a.Commits, b.Commits...),
		PRs: append(a.PRs, b.PRs...), SkeinActions: append(a.SkeinActions, b.SkeinActions...),
		Received: append(a.Received, b.Received...), Backgrounds: append(a.Backgrounds, b.Backgrounds...), Starts: append(a.Starts, b.Starts...),
		RunNows: append(a.RunNows, b.RunNows...), JobTakes: append(a.JobTakes, b.JobTakes...),
		ForgeCalls: append(a.ForgeCalls, b.ForgeCalls...),
	}
}

// Flush writes what x's feeder still holds.
func (x *Index) Flush() {
	x.mu.Lock()
	f := x.feeder
	x.mu.Unlock()
	if f != nil {
		_, _ = f.Flush(context.Background(), Budget{})
	}
}
