// Package fake is a spec.Anchor held in memory, for tests of everything above
// the anchors: it records every head it is asked to hold, and a test sets it to
// fail, to time out or to lie. It dials nothing.
package fake

import (
	"context"
	"crypto/sha256"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Anchor is a spec.Anchor, as every anchor is.
var _ spec.Anchor = (*Anchor)(nil)

// Name is what a receipt from this anchor says it was anchored by.
const Name = "fake"

// An Anchor holds heads in memory. Its switches are fields a test sets before
// the calls: none is read from the environment.
type Anchor struct {
	mu   sync.Mutex
	held []spec.Head
	// Fail, when set, is returned by Anchor, which holds nothing.
	Fail error
	// TimeOut makes Anchor wait for its context to end and return that
	// context's error, as a server that never answers does. It holds nothing.
	TimeOut bool
	// Lie makes Anchor hold the head and hand back a receipt that names
	// another head, with a proof made for that head. Verify must refuse it.
	Lie bool
	// At is the time a receipt says it was made: the zero time when unset,
	// so receipts are the same on every run.
	At time.Time
}

// New is an Anchor that holds what it is given and gives true receipts.
func New() *Anchor { return &Anchor{} }

// Held is every head Anchor was asked to hold and took, in order.
func (a *Anchor) Held() []spec.Head {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]spec.Head(nil), a.held...)
}

// proof is the bytes a receipt for h holds: a digest of the head, so another
// head gives another proof and Verify needs nothing but the receipt.
func proof(h spec.Head) []byte {
	sum := sha256.Sum256([]byte(Name + ":" + strconv.FormatUint(h.Seq, 10) + ":" + h.Hash))
	return sum[:]
}

// Anchor holds head and returns its receipt, or what Fail and TimeOut say.
func (a *Anchor) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	a.mu.Lock()
	fail, wait, lie, at := a.Fail, a.TimeOut, a.Lie, a.At
	a.mu.Unlock()
	if fail != nil {
		return spec.Receipt{}, fail
	}
	if wait {
		<-ctx.Done()
		return spec.Receipt{}, ctx.Err()
	}
	a.mu.Lock()
	a.held = append(a.held, head)
	a.mu.Unlock()
	named := head
	if lie {
		named = spec.Head{Seq: head.Seq + 1, Hash: head.Hash}
	}
	return spec.Receipt{Head: named, Anchor: Name, At: at, Proof: proof(named)}, nil
}

// Verify is nil when r is this anchor's receipt for head. It reads nothing but
// r, and never the context, so it passes under one that has ended.
func (a *Anchor) Verify(_ context.Context, head spec.Head, r spec.Receipt) error {
	if r.Anchor != Name {
		return errors.New("the receipt is not the fake anchor's")
	}
	if r.Head != head {
		return errors.New("the receipt names another head")
	}
	if string(r.Proof) != string(proof(r.Head)) {
		return errors.New("the proof is not the fake anchor's for the head")
	}
	return nil
}
