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

// CountSend is spec.SendLog's CountSend, recorded.
func (w engineKeptEdge) CountSend(ctx context.Context, c spec.SendCount) (int, error) {
	var n int
	err := w.r.CallContext(ctx, w.adapter, "sent", c.Project, func() (Sent, error) {
		var err error
		n, err = w.kept.CountSend(ctx, c)
		return Sent{}, err
	})
	return n, err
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
	var out []spec.Wait
	err := w.r.CallContext(ctx, w.adapter, "waits", project, func() (Sent, error) {
		var err error
		out, err = w.kept.Waits(ctx, project)
		return Sent{}, err
	})
	return out, err
}
