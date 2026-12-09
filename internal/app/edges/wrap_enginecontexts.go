package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Contexts is spec.EngineReads' Contexts, recorded.
func (w engineReadsEdge) Contexts(ctx context.Context, q spec.ContextsAsk) ([]spec.ContextReading, error) {
	return readThrough(ctx, w, "contexts", q.Project, func() ([]spec.ContextReading, error) { return w.reads.Contexts(ctx, q) })
}

// readThrough is read's answer, recorded as one call of op on target.
func readThrough[R any](ctx context.Context, w engineReadsEdge, op, target string, read func() (R, error)) (R, error) {
	var out R
	err := w.r.CallContext(ctx, w.adapter, op, target, func() (Sent, error) {
		var err error
		out, err = read()
		return Sent{}, err
	})
	return out, err
}
