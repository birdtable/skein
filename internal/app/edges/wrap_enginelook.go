package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineLook returns a spec.EngineLook that calls look through r, one
// edge event per request, and l, the engine door's row, registered in
// Linked; it is an error only where Register refuses l. It holds no state of
// its own and changes no argument and no result (7.7 rule 10).
func WrapEngineLook(look spec.EngineLook, r *Recorder, l Link) (spec.EngineLook, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineLookEdge{look: look, r: r, adapter: l.Adapter}, nil
}

type engineLookEdge struct {
	look    spec.EngineLook
	r       *Recorder
	adapter string
}

// OwnRun is spec.EngineLook's OwnRun, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineLookEdge) OwnRun(ctx context.Context) (spec.EngineOwnRun, error) {
	var out spec.EngineOwnRun
	err := w.r.CallContext(ctx, w.adapter, "own-run", "", func() (Sent, error) {
		var err error
		out, err = w.look.OwnRun(ctx)
		return Sent{}, err
	})
	return out, err
}

// Keeping is spec.EngineLook's Keeping, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineLookEdge) Keeping(ctx context.Context) ([]spec.Keeping, error) {
	var out []spec.Keeping
	err := w.r.CallContext(ctx, w.adapter, "keeping", "", func() (Sent, error) {
		var err error
		out, err = w.look.Keeping(ctx)
		return Sent{}, err
	})
	return out, err
}

// Jobs is spec.EngineLook's Jobs, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineLookEdge) Jobs(ctx context.Context) (spec.EngineJobs, error) {
	var out spec.EngineJobs
	err := w.r.CallContext(ctx, w.adapter, "jobs", "", func() (Sent, error) {
		var err error
		out, err = w.look.Jobs(ctx)
		return Sent{}, err
	})
	return out, err
}
