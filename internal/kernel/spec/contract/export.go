package contract

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An ExportCase is an Export and what the suite asks it: one that writes,
// one that cannot, and, where the adapter can say, how many heads the
// place it writes to holds.
type ExportCase struct {
	Export spec.Export
	// Down is the same adapter unable to write: its place unreachable, or
	// refusing.
	Down spec.Export
	// Written counts what Export's place holds; nil where the adapter
	// cannot read it back, and the once promise then holds the receipts
	// alone.
	Written func() int
}

// Export checks spec.Export, one subtest per promise: a
// head is written once, however often it is asked; a receipt names the
// head it was written for, who wrote it, when and its proof; and a write
// that failed is an error with no receipt, never a receipt beside an error.
// Each promise reads a case of its own, so they run side by side.
func Export(t *testing.T, factory func(*testing.T) ExportCase) {
	t.Helper()
	for _, p := range exportPromises() {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			c := factory(t)
			if faults := p.check(t.Context(), c); len(faults) > 0 {
				t.Errorf("%d fault(s):\n%s", len(faults), strings.Join(faults, "\n"))
			}
		})
	}
}

// exportHeads are the heads the suite writes: two links of one chain.
func exportHeads() []spec.Head {
	return []spec.Head{
		{Seq: 41, Hash: "sha256:4b5a49688776"},
		{Seq: 42, Hash: "sha256:655443322110"},
	}
}

// exportPromises are what Export asks, each a name and its check.
func exportPromises() []exportPromise {
	return []exportPromise{
		{"a head is written once", writtenOnce},
		{"a receipt names what was written", namesWhatWasWritten},
		{"a failed write is an error and no receipt", noReceiptOnFailure},
	}
}

// writtenOnce: the same head asked twice gives one receipt, and the place
// holds it once.
func writtenOnce(ctx context.Context, c ExportCase) []string {
	var out []string
	for _, h := range exportHeads() {
		before := written(c)
		a, ea := c.Export.Anchor(ctx, h)
		b, eb := c.Export.Anchor(ctx, h)
		if ea != nil || eb != nil {
			out = append(out, fmt.Sprintf("head %d of a place that writes: %v, %v", h.Seq, ea, eb))
			continue
		}
		if !sameReceipt(a, b) {
			out = append(out, fmt.Sprintf("head %d twice: two receipts, %+v then %+v", h.Seq, a, b))
		}
		if c.Written != nil {
			if n := written(c) - before; n != 1 {
				out = append(out, fmt.Sprintf("head %d asked twice is held %d times, want once", h.Seq, n))
			}
		}
	}
	return out
}

// namesWhatWasWritten: the receipt is for the head asked, from an anchor
// that says its name, at a time, with a proof.
func namesWhatWasWritten(ctx context.Context, c ExportCase) []string {
	var out []string
	for _, h := range exportHeads() {
		r, err := c.Export.Anchor(ctx, h)
		switch {
		case err != nil:
			out = append(out, fmt.Sprintf("head %d of a place that writes: %v", h.Seq, err))
		case r.Head != h:
			out = append(out, fmt.Sprintf("head %d's receipt names head %d %q", h.Seq, r.Head.Seq, r.Head.Hash))
		case r.Anchor == "":
			out = append(out, fmt.Sprintf("head %d's receipt names no anchor", h.Seq))
		case r.At.IsZero():
			out = append(out, fmt.Sprintf("head %d's receipt has no time", h.Seq))
		case len(r.Proof) == 0:
			out = append(out, fmt.Sprintf("head %d's receipt has no proof", h.Seq))
		}
	}
	return out
}

// noReceiptOnFailure: a place that cannot write answers an error and the
// zero receipt, so nothing reads it as written.
func noReceiptOnFailure(ctx context.Context, c ExportCase) []string {
	if c.Down == nil {
		return []string{"the case has no Export that cannot write"}
	}
	var out []string
	for _, h := range exportHeads() {
		r, err := c.Down.Anchor(ctx, h)
		switch {
		case err == nil:
			out = append(out, fmt.Sprintf("head %d to a place that cannot write: no error, receipt %+v", h.Seq, r))
		case !sameReceipt(r, spec.Receipt{}):
			out = append(out, fmt.Sprintf("head %d: a receipt %+v beside the error %q", h.Seq, r, err))
		}
	}
	return out
}

// written is what c's place holds, 0 where it cannot say.
func written(c ExportCase) int {
	if c.Written == nil {
		return 0
	}
	return c.Written()
}

// sameReceipt is whether a and b are one receipt: the same head, anchor,
// time and proof.
func sameReceipt(a, b spec.Receipt) bool {
	return a.Head == b.Head && a.Anchor == b.Anchor && a.At.Equal(b.At) && bytes.Equal(a.Proof, b.Proof)
}

type exportPromise struct {
	name  string
	check func(context.Context, ExportCase) []string
}
