package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapRuntime is rt with every call it makes outside skein recorded
// through r: a detect, a stand-down and a sessions read each append one
// skein.edge.runtime.<name>.<op> event, a failed one with its reason code.
// The start check that nothing starts while the session list
// can't be read rests on seeing those reads. rt is registered
// among the adapters linked, as runtime/<its name>. The wrapper holds no
// state of its own and changes no argument and no result: what rt returns
// is what it returns.
//
// Name and Caps answer from skein's own values, and Start and Resume only
// build a command line a launcher runs, whose call the launcher's edge
// records; none of the four is recorded.
//
// Only spec.Runtime's methods are wrapped. A caller that asks a runtime
// for an optional role (spec.Truster, spec.Sizer and the others) asks
// Unwrap's.
func WrapRuntime(r *Recorder, rt spec.Runtime) (spec.Runtime, error) {
	link := Link{Adapter: "runtime/" + rt.Name(), Direction: localExecAndFiles, Protocol: "process and file read",
		R9: "closed for starts while its session list can't be read (B-106)"}
	if err := Register(link); err != nil {
		return nil, err
	}
	return &runtimeEdge{r: r, rt: rt, name: rt.Name()}, nil
}

// runtimeEdge is a runtime whose outside calls are recorded.
type runtimeEdge struct {
	r    *Recorder
	rt   spec.Runtime
	name string
}

// call records fn as the runtime's op on target.
func (w *runtimeEdge) call(op, target string, fn func() (Sent, error)) error {
	return w.r.Call("runtime", w.name+"."+op, target, fn)
}

// Unwrap is the runtime underneath, for an optional role the wrapper does
// not carry.
func (w *runtimeEdge) Unwrap() spec.Runtime { return w.rt }

// Name is the runtime's own, not recorded.
func (w *runtimeEdge) Name() string { return w.rt.Name() }

// Caps are the runtime's own, not recorded.
func (w *runtimeEdge) Caps() spec.CapabilitySet { return w.rt.Caps() }

// Start is the runtime's command line, not recorded: it calls nothing.
func (w *runtimeEdge) Start(s spec.StartSpec) (spec.Command, error) { return w.rt.Start(s) }

// Resume is the runtime's command line, not recorded: it calls nothing.
func (w *runtimeEdge) Resume(ref spec.SessionRef, s spec.StartSpec) (spec.Command, error) {
	return w.rt.Resume(ref, s)
}

// Detect records the runtime's binary and version read, its target the
// runtime's name.
func (w *runtimeEdge) Detect(ctx context.Context) (spec.Info, error) {
	var info spec.Info
	err := w.call("detect", w.name, func() (Sent, error) {
		var err error
		info, err = w.rt.Detect(ctx)
		return Sent{}, err
	})
	return info, err
}

// StandDown records the runtime's stand-down request, its target the
// session's id.
func (w *runtimeEdge) StandDown(ctx context.Context, ref spec.SessionRef, nonce string) error {
	return w.call("standdown", ref.ID, func() (Sent, error) {
		return Sent{}, w.rt.StandDown(ctx, ref, nonce)
	})
}

// Sessions records the runtime's read of its own session records, its
// target the runtime's name.
func (w *runtimeEdge) Sessions(ctx context.Context) ([]spec.SessionRead, error) {
	var reads []spec.SessionRead
	err := w.call("sessions", w.name, func() (Sent, error) {
		var err error
		reads, err = w.rt.Sessions(ctx)
		return Sent{}, err
	})
	return reads, err
}
