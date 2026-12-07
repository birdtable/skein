package spool

import (
	"context"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// batchMost and batchAge are when a Batch sends what it holds: this many
// events, or its oldest held this long.
const (
	batchMost = 128
	batchAge  = 5 * time.Second
)

// A Batch is the machine's events on their way to To as well as the spool,
// several to a request, so an append waits on no socket of its own. What To
// does not take is not sent again: the line is written. A nil To only
// appends. The program Flushes it before it ends.
type Batch struct {
	To spec.MachineEvents

	mu    sync.Mutex
	held  []Event
	since time.Time
}

// AppendMachine is the package's AppendMachine of e, and the same event, as
// its line holds it, kept for To, which gets the events held when they are
// batchMost or the oldest of them is batchAge old.
func (b *Batch) AppendMachine(ctx context.Context, d paths.Dirs, e Event) error {
	if b.To == nil {
		return AppendMachineContext(ctx, d, e)
	}
	held, err := Held(e)
	if err != nil {
		return AppendMachineContext(ctx, d, e)
	}
	if err := AppendMachineContext(ctx, d, held); err != nil {
		return err
	}
	b.mu.Lock()
	if len(b.held) == 0 {
		b.since = time.Now()
	}
	b.held = append(b.held, held)
	due := len(b.held) >= batchMost || time.Since(b.since) >= batchAge
	b.mu.Unlock()
	if due {
		b.Flush(ctx)
	}
	return nil
}

// Flush gives To the events held, waiting at most sendWait.
func (b *Batch) Flush(ctx context.Context) {
	b.mu.Lock()
	held := b.held
	b.held = nil
	b.mu.Unlock()
	if len(held) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	_ = b.To.PutMachineEvents(ctx, held) //nolint:errcheck // R9: a record fails open, and the lines are written
}
