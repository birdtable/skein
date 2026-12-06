package contract

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An AnchorCase is an Anchor the suite publishes heads to.
type AnchorCase struct {
	Anchor spec.Anchor
}

// The heads the suite anchors: two links of one chain.
func anchorHeads() (first, second spec.Head) {
	return spec.Head{Seq: 41, Hash: "9f2c4e1a7b3d5f60819a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f70"},
		spec.Head{Seq: 42, Hash: "1e0d2c3b4a5968778695a4b3c2d1e0f1f2e3d4c5b6a798817263544536271809"}
}

// Anchor checks spec.Anchor, one subtest per promise: a receipt is bound
// to the head it was made for, another head gives another receipt, a
// changed receipt fails Verify, and Verify needs no network.
func Anchor(t *testing.T, factory func(*testing.T) AnchorCase) {
	t.Helper()
	for _, p := range anchorPromises() {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			for _, f := range p.check(t.Context(), factory(t)) {
				t.Error(f)
			}
		})
	}
}

// An anchorPromise is one promise of the suite: its name, and what failed.
type anchorPromise struct {
	name  string
	check func(context.Context, AnchorCase) []string
}

// anchorPromises are the suite's promises, in the order it runs them.
func anchorPromises() []anchorPromise {
	return []anchorPromise{
		{"a receipt is bound to its head", anchorBound},
		{"a second publish of another head gives another receipt", anchorAnother},
		{"a tampered receipt fails Verify", anchorTampered},
		{"Verify needs no network", anchorOffline},
	}
}

// anchorBound is the promise that a receipt names, and verifies against,
// the head it was made for alone.
func anchorBound(ctx context.Context, c AnchorCase) []string {
	anchorFirst, anchorSecond := anchorHeads()
	r, err := c.Anchor.Anchor(ctx, anchorFirst)
	if err != nil {
		return []string{fmt.Sprintf("Anchor(%+v): %v", anchorFirst, err)}
	}
	var out []string
	if r.Head != anchorFirst {
		out = append(out, fmt.Sprintf("the receipt for %+v names the head %+v", anchorFirst, r.Head))
	}
	if r.Anchor == "" || len(r.Proof) == 0 {
		out = append(out, fmt.Sprintf("the receipt %+v names no anchor or holds no proof", r))
	}
	if err := c.Anchor.Verify(ctx, anchorFirst, r); err != nil {
		out = append(out, fmt.Sprintf("the receipt does not verify against its own head: %v", err))
	}
	if c.Anchor.Verify(ctx, anchorSecond, r) == nil {
		out = append(out, fmt.Sprintf("the receipt for %+v verifies against %+v", anchorFirst, anchorSecond))
	}
	return out
}

// anchorAnother is the promise that another head gives a receipt of its own.
func anchorAnother(ctx context.Context, c AnchorCase) []string {
	anchorFirst, anchorSecond := anchorHeads()
	r1, err1 := c.Anchor.Anchor(ctx, anchorFirst)
	r2, err2 := c.Anchor.Anchor(ctx, anchorSecond)
	if err1 != nil || err2 != nil {
		return []string{fmt.Sprintf("Anchor: %v, %v", err1, err2)}
	}
	var out []string
	if r2.Head != anchorSecond || bytes.Equal(r1.Proof, r2.Proof) {
		out = append(out, fmt.Sprintf("the second head's receipt %+v is not its own: the first was %+v", r2, r1))
	}
	if err := c.Anchor.Verify(ctx, anchorSecond, r2); err != nil {
		out = append(out, fmt.Sprintf("the second receipt does not verify against its head: %v", err))
	}
	if c.Anchor.Verify(ctx, anchorFirst, r2) == nil {
		out = append(out, "the second head's receipt verifies against the first head")
	}
	return out
}

// anchorTampered is the promise that a receipt changed in any part fails Verify.
func anchorTampered(ctx context.Context, c AnchorCase) []string {
	anchorFirst, anchorSecond := anchorHeads()
	r, err := c.Anchor.Anchor(ctx, anchorFirst)
	if err != nil || len(r.Proof) == 0 {
		return []string{fmt.Sprintf("Anchor(%+v): %+v, %v", anchorFirst, r, err)}
	}
	flipped := r
	flipped.Proof = bytes.Clone(r.Proof)
	flipped.Proof[len(flipped.Proof)/2] ^= 0x01
	moved := r
	moved.Head = anchorSecond
	var out []string
	for what, bad := range map[string]spec.Receipt{
		"a proof with one bit changed":      flipped,
		"a receipt that names another head": moved,
		"a receipt with its proof cut":      {Head: r.Head, Anchor: r.Anchor, At: r.At, Proof: r.Proof[:len(r.Proof)-1]},
		"a receipt with no proof":           {Head: r.Head, Anchor: r.Anchor, At: r.At},
	} {
		if c.Anchor.Verify(ctx, anchorFirst, bad) == nil {
			out = append(out, what+" verifies")
		}
	}
	return out
}

// anchorOffline is the promise that Verify needs no network: it passes a good receipt under a context that has ended.
func anchorOffline(ctx context.Context, c AnchorCase) []string {
	anchorFirst, _ := anchorHeads()
	r, err := c.Anchor.Anchor(ctx, anchorFirst)
	if err != nil {
		return []string{fmt.Sprintf("Anchor(%+v): %v", anchorFirst, err)}
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if err := c.Anchor.Verify(ended, anchorFirst, r); err != nil {
		return []string{fmt.Sprintf("Verify under a context that has ended: %v: a receipt verifies offline, so Verify never waits on the context", err)}
	}
	return nil
}
