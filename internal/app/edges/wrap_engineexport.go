package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineExports returns a spec.EngineExports that calls e through r, one
// edge event per request, and l, the engine door's row, registered in
// Linked; it is an error only where Register refuses l. It holds no state of
// its own and changes no argument and no result (7.7 rule 10).
func WrapEngineExports(e spec.EngineExports, r *Recorder, l Link) (spec.EngineExports, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineExportsEdge{e: e, r: r, adapter: l.Adapter}, nil
}

type engineExportsEdge struct {
	e       spec.EngineExports
	r       *Recorder
	adapter string
}

// Export is spec.EngineExports' Export, recorded.
func (w engineExportsEdge) Export(ctx context.Context, fleet, name string) (spec.EngineExported, error) {
	var out spec.EngineExported
	err := w.r.CallContext(ctx, w.adapter, "export", "", func() (Sent, error) {
		var err error
		out, err = w.e.Export(ctx, fleet, name)
		return Sent{}, err
	})
	return out, err
}
