package ledger

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeBook keeps what it is handed, and answers with err.
type fakeBook struct {
	added []Line
	err   error
}

func (f *fakeBook) Add(_ context.Context, _ paths.Dirs, l Line) error {
	f.added = append(f.added, l)
	return f.err
}

func (f *fakeBook) Lines(paths.Dirs, string) ([]Line, int, error) { return f.added, 0, f.err }

func (f *fakeBook) Feed(context.Context, Store, paths.Dirs, string) error { return f.err }

// Append and Read go to the wired Book, which gets a line with its schema
// and its time and answers for both. With none wired each is ErrUnwired.
//
// What it costs when this fails: a program that wired no ledger drops its
// lines and reads an empty one, and nothing says so.
func TestTheLedgerGoesToTheWiredBook(t *testing.T) { //nolint:paralleltest // it swaps the process's one Book, so it runs before the parallel tests resume
	before := wired.Load()
	t.Cleanup(func() { wired.Store(before) })
	d := paths.Dirs{State: isolate.TempDir(t)}
	line := Line{Project: "acme", Action: Sent}

	wired.Store(nil)
	if err := Append(d, line); !errors.Is(err, ErrUnwired) {
		t.Errorf("Append with no Book: %v, want ErrUnwired", err)
	}
	if got, _, err := Read(d, "acme"); !errors.Is(err, ErrUnwired) || got != nil {
		t.Errorf("Read with no Book: %v and %d lines, want ErrUnwired and none", err, len(got))
	}

	down := errors.New("the book is down")
	f := &fakeBook{err: down}
	Use(f)
	if err := Append(d, line); !errors.Is(err, down) {
		t.Errorf("Append: %v, want the Book's own error", err)
	}
	if len(f.added) != 1 || f.added[0].Schema != Schema || f.added[0].At.IsZero() {
		t.Errorf("the Book was handed %+v, want one line with its schema and time", f.added)
	}
	if _, _, err := Read(d, "acme"); !errors.Is(err, down) {
		t.Errorf("Read: %v, want the Book's own error", err)
	}
}
