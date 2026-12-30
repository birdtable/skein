package ledger

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A Book is where the ledger is kept. Append, AppendContext and Read go to
// the one the program wired at start with Use.
type Book interface {
	// Add records l, a line already checked, with its schema and its time.
	Add(ctx context.Context, d paths.Dirs, l Line) error
	// Lines is project's lines, oldest first, or every line where project
	// is "", with the count of those that did not parse. A book that cannot
	// be read is an error, never an empty ledger.
	Lines(d paths.Dirs, project string) (lines []Line, bad int, err error)
}

// A Tailer is a Book that reads project's lines past the first after
// without copying those: a poll's read.
type Tailer interface {
	LinesAfter(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error)
}

// A Paster is a Book that reads project's lines past the first after
// alone, holding nothing of the chain: total is after and the lines past
// it where the after-th line is there, 0 where the chain is shorter now.
type Paster interface {
	LinesPast(d paths.Dirs, project string, after int) (tail []Line, total, bad int, err error)
}

// ErrUnwired is a ledger no Book was wired for: nothing is written and
// nothing is read.
var ErrUnwired = errors.New("the history is not wired: nothing was recorded or read")

var wired atomic.Pointer[Book] //nolint:gochecknoglobals // wired once at start, as redact.Use is

// Use makes b the book, and the build's spec.LedgerBook the Port over it
// (Register), so a program or a test binary that wires a book wires the port
// that reads it too. A program calls it once, before any command runs.
func Use(b Book) {
	wired.Store(&b)
	Register()
}

// Wired is whether a Book was wired, which a program that drops an
// append's error asks as it starts.
func Wired() bool {
	_, err := book()
	return err == nil
}

func book() (Book, error) {
	if b := wired.Load(); b != nil && *b != nil {
		return *b, nil
	}
	return nil, ErrUnwired
}
