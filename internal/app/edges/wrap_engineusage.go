package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineUsage returns a spec.EngineUsage that calls usage through r, one
// edge event per read, its target the fleet read, and l, the engine door's
// row, registered in Linked; it is an error only where Register refuses l.
// It holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapEngineUsage(usage spec.EngineUsage, r *Recorder, l Link) (spec.EngineUsage, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineUsageEdge{usage: usage, r: r, adapter: l.Adapter}, nil
}

type engineUsageEdge struct {
	usage   spec.EngineUsage
	r       *Recorder
	adapter string
}

// Usage is spec.EngineUsage's Usage, recorded.
func (w engineUsageEdge) Usage(ctx context.Context, q spec.UsageAsk) (spec.FleetUsage, error) {
	var out spec.FleetUsage
	read := func() (s Sent, err error) {
		out, err = w.usage.Usage(ctx, q)
		return s, err
	}
	return out, w.r.CallContext(ctx, w.adapter, "usage", q.Project, read)
}
