package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapGivenCopies returns a spec.GivenCopies that calls copies through r,
// one edge event per call, its target the fleet.
func WrapGivenCopies(copies spec.GivenCopies, r *Recorder, l Link) (spec.GivenCopies, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return givenCopiesEdge{copies: copies, r: r, adapter: l.Adapter}, nil
}

type givenCopiesEdge struct {
	copies  spec.GivenCopies
	r       *Recorder
	adapter string
}

// PutGiven is spec.GivenCopies' PutGiven, recorded.
//
//nolint:dupl // one wrapper per port method, as the door's are
func (w givenCopiesEdge) PutGiven(ctx context.Context, project, machine string, g spec.Given) error {
	return w.r.CallContext(ctx, w.adapter, "given-put", project, func() (Sent, error) {
		return Sent{}, w.copies.PutGiven(ctx, project, machine, g)
	})
}

// LastGiven is spec.GivenCopies' LastGiven, recorded.
//
//nolint:dupl // one wrapper per port method, as the door's are
func (w givenCopiesEdge) LastGiven(ctx context.Context, project string) (spec.Given, error) {
	var g spec.Given
	err := w.r.CallContext(ctx, w.adapter, "given", project, func() (Sent, error) {
		var err error
		g, err = w.copies.LastGiven(ctx, project)
		return Sent{}, err
	})
	return g, err
}
