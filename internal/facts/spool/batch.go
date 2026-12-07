package spool

import (
	"cmp"
	"context"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// batchMost and batchAge are when a Batch sends what it holds: this many
// events, or this long after the first of them was held.
const (
	batchMost = 128
	batchAge  = 10 * time.Second
)

// A Batch is the machine's events on their way to To as well as the spool,
// several to a request, so an append waits on no socket of its own. What To
// does not take is not sent again: the line is written. A nil To only
// appends. The program Flushes it before it ends; one that crashes loses
// what is held, from To alone.
type Batch struct {
	To    spec.MachineEvents
	every time.Duration // a test's batchAge; 0 is batchAge

	mu    sync.Mutex
	held  []Event
	timer *time.Timer

	sending sync.Mutex // held while To is given events
}

// AppendMachine is the package's AppendMachine of e, and the same event, as
// its line holds it, kept for To, which gets the events held when they are
// batchMost, or batchAge after the first of them was held.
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
	b.held = append(b.held, held)
	if len(b.held) == 1 {
		later := context.WithoutCancel(ctx)
		b.timer = time.AfterFunc(cmp.Or(b.every, batchAge), func() { b.Flush(later) })
	}
	due := len(b.held) >= batchMost
	b.mu.Unlock()
	if due {
		b.Flush(ctx)
	}
	return nil
}

// Flush gives To the events held, waiting at most sendWait. It returns only
// after a send already under way has ended, so a program that exits after it
// cuts none off.
func (b *Batch) Flush(ctx context.Context) {
	b.sending.Lock()
	defer b.sending.Unlock()
	b.mu.Lock()
	held := b.held
	b.held = nil
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.mu.Unlock()
	if len(held) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	_ = b.To.PutMachineEvents(ctx, held) //nolint:errcheck // R9: a record fails open, and the lines are written
}
