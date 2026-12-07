package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapAnchor is the anchor build makes with every Anchor going through rec:
// one edge event per send, its target to, and l, the anchor's row,
// registered in Linked. It is an error where build is, or where Register
// refuses l. Verify checks a receipt where it is and makes no call, so it
// goes through unrecorded.
func WrapAnchor(build func() (spec.Anchor, error), rec *Recorder, l Link, to string) (spec.Anchor, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	a, err := build()
	if err != nil {
		return nil, err
	}
	return anchorEdge{anchor: a, rec: rec, adapter: l.Adapter, to: to}, nil
}

type anchorEdge struct {
	anchor      spec.Anchor
	rec         *Recorder
	adapter, to string
}

// Anchor is the adapter's, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w anchorEdge) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	var out spec.Receipt
	err := w.rec.CallContext(ctx, w.adapter, "anchor", w.to, func() (Sent, error) {
		var err error
		out, err = w.anchor.Anchor(ctx, head)
		return Sent{}, err
	})
	return out, err
}

// Verify is the adapter's.
func (w anchorEdge) Verify(ctx context.Context, head spec.Head, r spec.Receipt) error {
	return w.anchor.Verify(ctx, head, r)
}
