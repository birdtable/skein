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

// OpenNotices is spec.EngineReads' OpenNotices, recorded.
func (w engineReadsEdge) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	return recordedRead(ctx, w, "notices", project, func() ([]spec.Notice, error) { return w.reads.OpenNotices(ctx, project) })
}

// recordedRead is read's answer, called through w's recorder as call on
// project.
func recordedRead[T any](ctx context.Context, w engineReadsEdge, call, project string, read func() (T, error)) (T, error) {
	return recorded(ctx, w.r, w.adapter, call, project, read)
}
