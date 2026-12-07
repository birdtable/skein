package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineKept returns a spec.EngineKept that calls kept through r, one
// edge event per request, its target the fleet it names, and l, the engine
// door's row, registered in Linked; it is an error only where Register
// refuses l. It holds no state of its own and changes no argument and no
// result (7.7 rule 10).
func WrapEngineKept(kept spec.EngineKept, r *Recorder, l Link) (spec.EngineKept, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineKeptEdge{kept: kept, r: r, adapter: l.Adapter}, nil
}

type engineKeptEdge struct {
	kept    spec.EngineKept
	r       *Recorder
	adapter string
}

// keptCall makes call through w's recorder, one edge event named op for the
// fleet project, and is what call returned.
func keptCall[T any](ctx context.Context, w engineKeptEdge, op, project string, call func() (T, error)) (T, error) {
	var out T
	err := w.r.CallContext(ctx, w.adapter, op, project, func() (Sent, error) {
		var err error
		out, err = call()
		return Sent{}, err
	})
	return out, err
}

// CountSend is spec.SendLog's CountSend, recorded.
func (w engineKeptEdge) CountSend(ctx context.Context, c spec.SendCount) (int, error) {
	return keptCall(ctx, w, "sent", c.Project, func() (int, error) { return w.kept.CountSend(ctx, c) })
}

// PutWait is spec.WaitRecord's PutWait, recorded.
func (w engineKeptEdge) PutWait(ctx context.Context, project string, wait spec.Wait) error {
	return w.r.CallContext(ctx, w.adapter, "wait", project, func() (Sent, error) {
		return Sent{}, w.kept.PutWait(ctx, project, wait)
	})
}

// RemoveWait is spec.WaitRecord's RemoveWait, recorded.
func (w engineKeptEdge) RemoveWait(ctx context.Context, project string, wait spec.Wait) error {
	return w.r.CallContext(ctx, w.adapter, "wait-done", project, func() (Sent, error) {
		return Sent{}, w.kept.RemoveWait(ctx, project, wait)
	})
}

// Waits is spec.WaitRecord's Waits, recorded.
func (w engineKeptEdge) Waits(ctx context.Context, project string) ([]spec.Wait, error) {
	return keptCall(ctx, w, "waits", project, func() ([]spec.Wait, error) { return w.kept.Waits(ctx, project) })
}
