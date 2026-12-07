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
	// Feed notes in store what project's lines say past where store holds
	// them.
	Feed(ctx context.Context, store Store, d paths.Dirs, project string) error
}

// ErrUnwired is a ledger no Book was wired for: nothing is written and
// nothing is read.
var ErrUnwired = errors.New("the ledger is not wired: nothing was recorded or read")

var wired atomic.Pointer[Book] //nolint:gochecknoglobals // wired once at start, as redact.Use is

// Use makes b the book. A program calls it once, before any command runs.
func Use(b Book) { wired.Store(&b) }

func book() (Book, error) {
	if b := wired.Load(); b != nil {
		return *b, nil
	}
	return nil, ErrUnwired
}
