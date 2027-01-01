package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ServiceLink is how the edges' table lists the Engine's host, the
// machine's service manager, which its wiring in cmd/skein gives
// WrapService.
func ServiceLink() Link {
	return Link{
		Adapter:   "service",
		Direction: localExecAndFiles,
		Protocol:  "process: the machine's service manager, through go-proc/service; the Engine's unit file",
		R9:        "closed for the Engine's unit: an unread state refuses what up and down do to it (R5), and a load or a removal the service manager refuses stops them by name",
	}
}

// WrapService returns a spec.Service that calls s through r, one edge
// event per call to the service manager (Install, Move, Remove, Restart, Start
// and State), its target the unit's label, and l, its row,
// registered in Linked; it is an error only where Register refuses l.
// What only names or reads a unit file (Label, Unit, UnitFile, Units, UnitHolds,
// UnitProgram, UnitPath) asks the service manager nothing and passes through unrecorded.
// It holds no state of its own and changes no argument and no result
// (7.7 rule 10).
func WrapService(s spec.Service, r *Recorder, l Link) (spec.Service, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return &serviceEdge{Service: s, s: s, r: r, adapter: l.Adapter}, nil
}

// serviceEdge embeds the bare service for the calls that ask the service
// manager nothing, and records the rest.
type serviceEdge struct {
	spec.Service
	s       spec.Service
	r       *Recorder
	adapter string
}

// Unwrap is the service it records, for a check of how it was built.
func (w *serviceEdge) Unwrap() spec.Service { return w.s }

// Install is spec.Service's Install, recorded.
func (w *serviceEdge) Install(ctx context.Context, u spec.ServiceUnit) error {
	return w.r.CallContext(ctx, w.adapter, "install", u.Label, func() (Sent, error) {
		return Sent{}, w.s.Install(ctx, u)
	})
}

// Move is spec.Service's Move, recorded.
func (w *serviceEdge) Move(ctx context.Context, u spec.ServiceUnit) (moved bool, err error) {
	err = w.r.CallContext(ctx, w.adapter, "move", u.Label, func() (Sent, error) {
		moved, err = w.s.Move(ctx, u)
		return Sent{}, err
	})
	return moved, err
}

// Remove is spec.Service's Remove, recorded.
func (w *serviceEdge) Remove(ctx context.Context, label string) error {
	return w.r.CallContext(ctx, w.adapter, "remove", label, func() (Sent, error) {
		return Sent{}, w.s.Remove(ctx, label)
	})
}

// Enable is spec.Service's Enable, recorded.
func (w *serviceEdge) Enable(ctx context.Context, u spec.ServiceUnit) error {
	return w.r.CallContext(ctx, w.adapter, "enable", u.Label, func() (Sent, error) {
		return Sent{}, w.s.Enable(ctx, u)
	})
}

// Disable is spec.Service's Disable, recorded.
func (w *serviceEdge) Disable(ctx context.Context, label string) error {
	return w.r.CallContext(ctx, w.adapter, "disable", label, func() (Sent, error) {
		return Sent{}, w.s.Disable(ctx, label)
	})
}

// Restart is spec.Service's Restart, recorded.
func (w *serviceEdge) Restart(ctx context.Context, label string) error {
	return w.r.CallContext(ctx, w.adapter, "restart", label, func() (Sent, error) {
		return Sent{}, w.s.Restart(ctx, label)
	})
}

// Start is spec.Service's Start, recorded.
func (w *serviceEdge) Start(ctx context.Context, label string) error {
	return w.r.CallContext(ctx, w.adapter, "start", label, func() (Sent, error) {
		return Sent{}, w.s.Start(ctx, label)
	})
}

// State is spec.Service's State, recorded.
func (w *serviceEdge) State(ctx context.Context, label string) (job spec.ServiceJob, err error) {
	err = w.r.CallContext(ctx, w.adapter, "state", label, func() (Sent, error) {
		job, err = w.s.State(ctx, label)
		return Sent{}, err
	})
	return job, err
}
