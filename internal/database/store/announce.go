//go:build cgo

package store

import (
	"context"
	"database/sql"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The tables whose writes a Writer announces: what the Engine's stream of
// commits tells its readers moved.
const (
	agentStateTable = spec.MovedAgentStates
	eventsTable     = spec.MovedEvents
)

// Announce has tell told, after each commit, what its writes that
// committed moved, each once, in the order first written; a commit that
// moved none tells nothing. A write names a table where it was queued to
// one, and a ledger line or an event names its agent and what it was (a
// line's action and its place on its machine's chain, an event's kind with
// its time and a start's source) wherever in a transaction it is written.
// Lines alike but for their place are told once, with the last one's. The
// stream fills in each spec.Moved's Project and Cursor. It is told on the
// writer's goroutine before the writes' callers are answered, so it must not
// wait: a caller told its write committed knows its table was announced. A
// later Announce replaces tell; nil stops it.
func (w *Writer) Announce(tell func(moved []spec.Moved)) {
	if tell == nil {
		w.announce.Store(nil)
		return
	}
	w.announce.Store(&tell)
}

// marksKey is the context key a write finds its marks under.
type marksKey struct{}

// withMarks is ctx with to, where what a write marks (mark) is kept.
func withMarks(ctx context.Context, to *[]spec.Moved) context.Context {
	return context.WithValue(ctx, marksKey{}, to)
}

// mark keeps m as moved by the write ctx was handed to, where the writer
// keeps marks for it; a write made outside the writer's jobs marks nothing.
func mark(ctx context.Context, m spec.Moved) {
	if to, ok := ctx.Value(marksKey{}).(*[]spec.Moved); ok {
		*to = append(*to, m)
	}
}

// marking is batch's writes, each keeping what it marks in marks[i], begun
// again at each try, so a write made again after its transaction rolled
// back marks only what its last try wrote.
func marking(batch []job, marks [][]spec.Moved) []write {
	ws := make([]write, len(batch))
	for i, j := range batch {
		ws[i] = func(ctx context.Context, tx *sql.Tx) error {
			marks[i] = marks[i][:0]
			return j.w(withMarks(ctx, &marks[i]), tx)
		}
	}
	return ws
}

// moved tells Announce's func what batch's writes moved that committed, by
// errs: each job's marks, and its table where it marked none of it.
func (w *Writer) moved(batch []job, errs []error, marks [][]spec.Moved) {
	tell := w.announce.Load()
	if tell == nil {
		return
	}
	var out []spec.Moved
	add := func(m spec.Moved) {
		i := slices.IndexFunc(out, func(o spec.Moved) bool { o.Line = m.Line; return o == m })
		if i < 0 {
			out = append(out, m)
			return
		}
		out[i].Line = max(out[i].Line, m.Line)
	}
	for i, j := range batch {
		if errs[i] != nil {
			continue
		}
		var own []spec.Moved
		if i < len(marks) {
			own = marks[i]
		}
		for _, m := range own {
			add(by(m, j))
		}
		if j.table != "" && !slices.ContainsFunc(own, func(m spec.Moved) bool { return m.Table == j.table }) {
			add(by(spec.Moved{Table: j.table}, j))
		}
	}
	if len(out) > 0 {
		(*tell)(out)
	}
}

// by is m naming the message whose write j is, where it moved the bindings:
// the one table whose mover the Engine tells apart.
func by(m spec.Moved, j job) spec.Moved {
	if m.Table == spec.MovedBindings {
		m.By = j.by
	}
	return m
}
