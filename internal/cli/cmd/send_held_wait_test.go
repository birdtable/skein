package cmd

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// heldRows is an inbox whose agent has one note waiting, each read counted.
// A read that waits is released after hold, with the note taken.
type heldRows struct {
	spec.InboxRows
	reads atomic.Int32
	hold  time.Duration
}

func (h *heldRows) HeldNotes(context.Context, string, string, string) ([]spec.HeldNote, error) {
	h.reads.Add(1)
	return []spec.HeldNote{{Agent: "builder-2"}}, nil
}

// heldWaiter is heldRows at an Engine that holds the read.
type heldWaiter struct{ *heldRows }

func (h heldWaiter) HeldNotesWithin(ctx context.Context, _, _, _ string, wait time.Duration) ([]spec.HeldNote, error) {
	h.reads.Add(1)
	select {
	case <-time.After(min(h.hold, wait)):
	case <-ctx.Done():
	}
	if h.hold <= wait {
		return nil, nil
	}
	return []spec.HeldNote{{Agent: "builder-2"}}, nil
}

// send waits for the hook to take a note with one read held at the Engine,
// not a read every 100 ms: a note taken after 400 ms is one call and no note
// left; where the Engine answers at once it asks every 100 ms, as before,
// and says the note still waits when the wait ends.
//
// What it costs when this fails: a waiting send puts 10 calls a second on
// the Engine's door, 158 a minute on a quiet machine, for each seat.
func TestSendWaitsOnOneHeldCallNotAQuestionEvery100ms(t *testing.T) { //nolint:paralleltest // serial: it swaps deliveredWithin and the wired inbox, the package's own
	swap(t, &deliveredWithin, 5*time.Second)
	t.Cleanup(func() { inbox.Use(inbox.NewMemory()) })
	use := func(rows spec.InboxRows) {
		inbox.Use(inbox.Rows{Open: func(string, string) (spec.InboxRows, error) { return rows, nil }, Machine: func() string { return "box" }})
	}

	held := &heldRows{hold: 400 * time.Millisecond}
	use(heldWaiter{held})
	if n, _, _ := stillHeld(paths.Dirs{State: isolate.TempDir(t)}, "acme", "builder-2"); n != 0 {
		t.Errorf("the note was taken after 400 ms, and %d are still held", n)
	}
	if got := held.reads.Load(); got != 1 {
		t.Errorf("send waited with %d calls, want 1 held call", got)
	}

	swap(t, &deliveredWithin, 350*time.Millisecond)
	plain := &heldRows{}
	use(plain)
	if n, _, _ := stillHeld(paths.Dirs{State: isolate.TempDir(t)}, "acme", "builder-2"); n != 1 {
		t.Errorf("an Engine that answers at once left %d held, want the 1 note", n)
	}
	if got := plain.reads.Load(); got < 2 || got > 6 {
		t.Errorf("an Engine that answers at once was asked %d times in 350 ms, want one every 100 ms", got)
	}
}
