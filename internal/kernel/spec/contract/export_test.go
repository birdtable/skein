package contract

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// place is a write-once store an Export writes heads to, in the test's
// memory: what anchor/tsa's server or a bucket holds.
type place struct {
	mu   sync.Mutex
	held map[spec.Head]spec.Receipt
	down string
}

// Anchor writes head once and hands back its receipt; asked again, it
// hands back the receipt it holds.
func (p *place) Anchor(_ context.Context, head spec.Head) (spec.Receipt, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down != "" {
		return spec.Receipt{}, fmt.Errorf("anchor %d: %s", head.Seq, p.down)
	}
	if r, ok := p.held[head]; ok {
		return r, nil
	}
	r := spec.Receipt{
		Head:   head,
		Anchor: "example.com/tsa",
		At:     time.Date(2026, 12, 4, 9, 0, int(head.Seq), 0, time.UTC),
		Proof:  []byte("token:" + head.Hash),
	}
	p.held[head] = r
	return r, nil
}

// Verify is nil when r is the receipt the place holds for head: it reads
// its own memory and dials nothing, as spec.Anchor asks.
func (p *place) Verify(_ context.Context, head spec.Head, r spec.Receipt) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if held, ok := p.held[head]; !ok || !sameReceipt(held, r) {
		return fmt.Errorf("verify %d: the place holds no such receipt for this head", head.Seq)
	}
	return nil
}

func (p *place) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.held)
}

// exportCase is the place that writes and the same place down.
func exportCase(*testing.T) ExportCase {
	up := &place{held: map[spec.Head]spec.Receipt{}}
	return ExportCase{Export: up, Down: &place{held: map[spec.Head]spec.Receipt{}, down: "the server answered 503"}, Written: up.count}
}

// #2566: the suite every Export is held to, run against a place in memory.
//
// What it costs when this fails: each anchor decides on its own what a
// receipt holds, and a head written twice, or a write that failed, reads
// as one proof of the chain.
func TestExportContract(t *testing.T) {
	t.Parallel()
	Export(t, exportCase)
}

// receiptOnError hands back a receipt beside its error: the fault the
// suite exists to catch.
type receiptOnError struct{ *place }

func (r receiptOnError) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	_, err := r.place.Anchor(ctx, head)
	return spec.Receipt{Head: head, Anchor: "example.com/tsa", Proof: []byte("half")}, err
}

// silentFailure answers a failed write with no error and no receipt.
type silentFailure struct{ *place }

func (silentFailure) Anchor(context.Context, spec.Head) (spec.Receipt, error) {
	return spec.Receipt{}, nil
}

// writesTwice writes a head afresh each time it is asked.
type writesTwice struct {
	*place
	n *int
}

func (w writesTwice) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	*w.n++
	r, err := w.place.Anchor(ctx, head)
	r.At = r.At.Add(time.Duration(*w.n) * time.Second)
	return r, err
}

// heldTwice keeps a second copy of a head it was asked again.
type heldTwice struct {
	*place
	extra *int
}

func (h heldTwice) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	h.mu.Lock()
	_, again := h.held[head]
	h.mu.Unlock()
	if again {
		*h.extra++
	}
	return h.place.Anchor(ctx, head)
}

// otherHead hands back the receipt of a head it was not asked.
type otherHead struct{ *place }

func (o otherHead) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	r, err := o.place.Anchor(ctx, head)
	r.Head.Seq++
	return r, err
}

// noProof hands back a receipt with no proof in it.
type noProof struct{ *place }

func (n noProof) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	r, err := n.place.Anchor(ctx, head)
	r.Proof = nil
	return r, err
}

// #2566: the suite fails the adapters it exists to catch, each fault the
// promise named.
//
// What it costs when this fails: the suite passes an Export that hands
// back a receipt for a write that failed, and holds nothing.
func TestExportContractFailsTheFaultyAdapter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		wrap    func(ExportCase) ExportCase
		promise string
	}{
		{"a receipt after an error", func(c ExportCase) ExportCase {
			c.Down = receiptOnError{c.Down.(*place)}
			return c
		}, "a failed write is an error and no receipt"},
		{"a failure with no error", func(c ExportCase) ExportCase {
			c.Down = silentFailure{c.Down.(*place)}
			return c
		}, "a failed write is an error and no receipt"},
		{"no Export that cannot write", func(c ExportCase) ExportCase {
			c.Down = nil
			return c
		}, "a failed write is an error and no receipt"},
		{"a head written afresh each time", func(c ExportCase) ExportCase {
			c.Export = writesTwice{c.Export.(*place), new(int)}
			return c
		}, "a head is written once"},
		{"a head held twice", func(c ExportCase) ExportCase {
			p, extra := c.Export.(*place), new(int)
			c.Export = heldTwice{p, extra}
			c.Written = func() int { return p.count() + *extra }
			return c
		}, "a head is written once"},
		{"a receipt for another head", func(c ExportCase) ExportCase {
			c.Export = otherHead{c.Export.(*place)}
			return c
		}, "a receipt names what was written"},
		{"a receipt with no proof", func(c ExportCase) ExportCase {
			c.Export = noProof{c.Export.(*place)}
			return c
		}, "a receipt names what was written"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := tc.wrap(exportCase(t))
			for _, p := range exportPromises() {
				if p.name == tc.promise && len(p.check(t.Context(), c)) == 0 {
					t.Errorf("promise %q passed a faulty adapter", p.name)
				}
			}
		})
	}
}
