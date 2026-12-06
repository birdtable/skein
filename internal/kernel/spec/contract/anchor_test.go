package contract

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keyed is a right anchor, the suite's own and no adapter: its proof is an
// HMAC of the head under a key it was built with, so Verify checks a
// receipt offline from what the receipt holds.
type keyed struct{ key []byte }

func (a keyed) mac(h spec.Head) []byte {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(strconv.FormatUint(h.Seq, 10) + ":" + h.Hash))
	return m.Sum(nil)
}

func (a keyed) Anchor(_ context.Context, h spec.Head) (spec.Receipt, error) {
	return spec.Receipt{Head: h, Anchor: "keyed", At: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), Proof: a.mac(h)}, nil
}

func (a keyed) Verify(_ context.Context, h spec.Head, r spec.Receipt) error {
	if r.Head != h || !hmac.Equal(r.Proof, a.mac(h)) {
		return errors.New("the receipt is not this anchor's for the head")
	}
	return nil
}

func keyedCase(*testing.T) AnchorCase { return AnchorCase{Anchor: keyed{key: []byte("made-up key")}} }

// The suite, run against the right anchor.
//
// What it costs when this fails: the first anchor adapter is written
// against a contract that refuses nothing, and a receipt for one head
// passes as the proof of another.
func TestAnchorContract(t *testing.T) {
	t.Parallel()
	Anchor(t, keyedCase)
}

// oneReceipt gives one receipt whatever head it is handed: the fault the
// issue's drive names.
type oneReceipt struct{ keyed }

func (a oneReceipt) Anchor(ctx context.Context, _ spec.Head) (spec.Receipt, error) {
	return a.keyed.Anchor(ctx, spec.Head{Seq: 1, Hash: "00"})
}

// anyHead verifies a receipt against any head: it checks the proof and not
// that the receipt names the head.
type anyHead struct{ keyed }

func (a anyHead) Verify(_ context.Context, _ spec.Head, r spec.Receipt) error {
	if !hmac.Equal(r.Proof, a.mac(r.Head)) {
		return errors.New("bad proof")
	}
	return nil
}

// proofBlind checks that the receipt names the head and never its proof.
type proofBlind struct{ keyed }

func (proofBlind) Verify(_ context.Context, h spec.Head, r spec.Receipt) error {
	if r.Head != h {
		return errors.New("another head")
	}
	return nil
}

// oneProof gives every head the same proof.
type oneProof struct{ keyed }

func (a oneProof) Anchor(_ context.Context, h spec.Head) (spec.Receipt, error) {
	return spec.Receipt{Head: h, Anchor: "one", Proof: []byte("the same proof")}, nil
}

func (oneProof) Verify(_ context.Context, h spec.Head, r spec.Receipt) error {
	if r.Head != h || !bytes.Equal(r.Proof, []byte("the same proof")) {
		return errors.New("no")
	}
	return nil
}

// dials asks a server to verify, so it fails once the context has ended.
type dials struct{ keyed }

func (a dials) Verify(ctx context.Context, h spec.Head, r spec.Receipt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return a.keyed.Verify(ctx, h, r)
}

// The suite fails the anchors it exists to catch: each fault fails the
// promise named, and the right anchor fails none.
//
// What it costs when this fails: the suite passes an anchor whose receipt
// proves any head, or one that needs a server to verify, and holds nothing.
func TestAnchorContractFailsTheWrongAnchor(t *testing.T) {
	t.Parallel()
	key := []byte("made-up key")
	for _, tc := range []struct {
		name    string
		anchor  spec.Anchor
		promise string
	}{
		{"the same receipt for any head", oneReceipt{keyed{key}}, "a receipt is bound to its head"},
		{"a receipt verifies against any head", anyHead{keyed{key}}, "a receipt is bound to its head"},
		{"one proof for every head", oneProof{keyed{key}}, "a second publish of another head gives another receipt"},
		{"the proof is never checked", proofBlind{keyed{key}}, "a tampered receipt fails Verify"},
		{"Verify asks a server", dials{keyed{key}}, "Verify needs no network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			failed := false
			for _, p := range anchorPromises() {
				if p.name == tc.promise {
					failed = len(p.check(t.Context(), AnchorCase{Anchor: tc.anchor})) > 0
				}
			}
			if !failed {
				t.Errorf("promise %q passed %s", tc.promise, tc.name)
			}
		})
	}
	for _, p := range anchorPromises() {
		if f := p.check(t.Context(), keyedCase(t)); len(f) > 0 {
			t.Errorf("promise %q fails the right anchor: %v", p.name, f)
		}
	}
}
