package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineRestores returns a spec.EngineRestores that calls re through r,
// one edge event per restore, its target the fleet, and l, the engine door's
// row, registered in Linked; it is an error only where Register refuses l.
// It holds no state of its own and changes no argument and no result.
func WrapEngineRestores(re spec.EngineRestores, r *Recorder, l Link) (spec.EngineRestores, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineRestoresEdge{re: re, r: r, adapter: l.Adapter}, nil
}

type engineRestoresEdge struct {
	re      spec.EngineRestores
	r       *Recorder
	adapter string
}

// Restore is spec.EngineRestores' Restore, recorded.
func (w engineRestoresEdge) Restore(ctx context.Context, name, backup string) (string, error) {
	var kept string
	err := w.r.CallContext(ctx, w.adapter, "restore", name, func() (Sent, error) {
		var err error
		kept, err = w.re.Restore(ctx, name, backup)
		return Sent{}, err
	})
	return kept, err
}
