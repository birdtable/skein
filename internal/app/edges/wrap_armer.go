package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ArmerLink is how the edges' table lists hatch, which its wiring
// in cmd/skein gives WrapArmer.
func ArmerLink() Link {
	return Link{
		Adapter:   "hatch",
		Direction: localExecAndFiles,
		Protocol:  "process: hatch hook arm, hatch hook armed",
		R9:        "open: a missing or failed hatch is a plan warning and doctor's red line, never a refused start",
	}
}

// WrapArmer returns a spec.HookArmer that calls a through r, one edge event
// per call, its target the clone, and l, hatch's row,
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapArmer(a spec.HookArmer, r *Recorder, l Link) (spec.HookArmer, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return &armerEdge{a: a, r: r}, nil
}

type armerEdge struct {
	a spec.HookArmer
	r *Recorder
}

// Armed is spec.HookArmer's Armed, recorded.
func (w *armerEdge) Armed(ctx context.Context, dir, folder, from string) (ok bool, why string, err error) {
	err = w.r.CallContext(ctx, "hatch", "armed", dir, func() (Sent, error) {
		ok, why, err = w.a.Armed(ctx, dir, folder, from)
		return Sent{}, err
	})
	return ok, why, err
}

// Arm is spec.HookArmer's Arm, recorded.
func (w *armerEdge) Arm(ctx context.Context, dir, folder, from string) error {
	return act(ctx, func(fn func() (Sent, error)) error { return w.r.CallContext(ctx, "hatch", "arm", dir, fn) },
		func(ctx context.Context) (Sent, error) { return Sent{}, w.a.Arm(ctx, dir, folder, from) })
}
