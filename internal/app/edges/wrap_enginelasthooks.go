package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// LastHooks is spec.EngineReads' LastHooks, recorded.
func (w engineReadsEdge) LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	var out []spec.LastHook
	err := w.r.CallContext(ctx, w.adapter, "last-hooks", q.Project, func() (Sent, error) {
		var err error
		out, err = w.reads.LastHooks(ctx, q)
		return Sent{}, err
	})
	return out, err
}
