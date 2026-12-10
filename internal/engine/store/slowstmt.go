//go:build cgo

package store

import (
	"regexp"
	"time"
)

// TellSlowStatements has tell told each statement, a read or a write, that
// ran on one of the database's connections for longer than SlowWrite: its
// text, shortened (statementLine), and how long it took. A slow transaction
// (TellSlow) says who held the writer; this says which statement took the
// time, and also a read, which holds no writer but takes the database's
// threads from everything else. It is told on the goroutine that ran the
// statement, so it must not wait. A later call replaces tell; nil stops it.
func (w *Writer) TellSlowStatements(tell func(stmt string, took time.Duration)) {
	if w.s.hot == nil {
		return
	}
	if tell == nil {
		w.s.hot.slow.Store(nil)
		return
	}
	w.s.hot.slow.Store(&tell)
}

// timed tells TellSlowStatements' func of q, began at began, where it ran
// past the connector's limit.
func (c *preparing) timed(q string, began time.Time) {
	tell := c.slow.Load()
	if tell == nil {
		return
	}
	after := time.Duration(c.after.Load())
	if after == 0 {
		after = SlowWrite
	}
	if took := time.Since(began); took > after {
		(*tell)(statementLine(q), took)
	}
}

// statementLineMax is how much of a statement's text a slow line keeps: its
// start names it, which is what the line is for.
const statementLineMax = 160

// spaces is a run of white space, which a statement's line holds as one.
var spaces = regexp.MustCompile(`\s+`)

// statementLine is q on one line, cut at statementLineMax. The store's
// statements carry their values as arguments, so the text is the store's own.
func statementLine(q string) string {
	q = spaces.ReplaceAllString(q, " ")
	if len(q) > statementLineMax {
		q = q[:statementLineMax] + "…"
	}
	return q
}
