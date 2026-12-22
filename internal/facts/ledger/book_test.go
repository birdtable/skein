package ledger

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/leftstep"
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

	// A step that was left records no line, and the one of an act let in
	// before is recorded, its context ended or not.
	kept := &fakeBook{}
	Use(kept)
	if err := AppendDone(leftstep.Context(t), d, line); !errors.Is(err, step.ErrLeft) || len(kept.added) != 0 {
		t.Errorf("AppendDone of a step that was left: %v and %d lines, want it refused and none", err, len(kept.added))
	}
	left := make(chan struct{})
	limits := step.Limits{Limit: time.Millisecond, Late: func(int) { close(left) }}
	err := step.Run(t.Context(), limits, func(ctx context.Context) error {
		return step.Act(ctx, func(ctx context.Context) error {
			<-left
			return AppendDone(ctx, d, line)
		})
	})
	if !errors.Is(err, step.ErrLeft) || len(kept.added) != 1 {
		t.Errorf("the line of an act let in: %v and %d lines, want the step left and the line kept", err, len(kept.added))
	}
	over, end := context.WithCancel(t.Context())
	end()
	if err := AppendDone(over, d, line); err != nil || len(kept.added) != 2 {
		t.Errorf("the line of what was done, its context ended since: %v and %d lines, want it kept", err, len(kept.added))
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
