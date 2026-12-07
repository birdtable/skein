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

func (w givenCopiesEdge) call(ctx context.Context, op, project string, do func() error) error {
	return w.r.CallContext(ctx, w.adapter, op, project, func() (Sent, error) { return Sent{}, do() })
}

// PutGiven is spec.GivenCopies' PutGiven, recorded.
func (w givenCopiesEdge) PutGiven(ctx context.Context, project, machine string, g spec.Given) error {
	return w.call(ctx, "given-put", project, func() error { return w.copies.PutGiven(ctx, project, machine, g) })
}

// LastGiven is spec.GivenCopies' LastGiven, recorded.
func (w givenCopiesEdge) LastGiven(ctx context.Context, project string) (g spec.Given, err error) {
	err = w.call(ctx, "given", project, func() error {
		g, err = w.copies.LastGiven(ctx, project)
		return err
	})
	return g, err
}
