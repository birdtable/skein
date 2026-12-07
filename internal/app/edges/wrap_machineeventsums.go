package edges

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapMachineEventSums returns a spec.MachineEventSums that calls sums
// through r, one edge event per read, its target the kind asked for, and l,
// the engine door's row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result (7.7 rule 10).
func WrapMachineEventSums(sums spec.MachineEventSums, r *Recorder, l Link) (spec.MachineEventSums, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return machineSumsEdge{sums: sums, r: r, adapter: l.Adapter}, nil
}

type machineSumsEdge struct {
	sums    spec.MachineEventSums
	r       *Recorder
	adapter string
}

// MachineEventSums is spec.MachineEventSums' MachineEventSums, recorded.
func (w machineSumsEdge) MachineEventSums(ctx context.Context, kind string, from, to time.Time) (out []spec.EventSum, err error) {
	err = w.r.CallContext(ctx, w.adapter, "machine-event-sums", kind, func() (Sent, error) {
		out, err = w.sums.MachineEventSums(ctx, kind, from, to)
		return Sent{}, err
	})
	return out, err
}
