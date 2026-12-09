package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapHoldRows returns a spec.HoldRows that calls rows through r, one edge
// event per call, its target the fleet. l, the engine door's row, is
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapHoldRows(rows spec.HoldRows, r *Recorder, l Link) (spec.HoldRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return holdRowsEdge{rows: rows, r: r, adapter: l.Adapter}, nil
}

type holdRowsEdge struct {
	rows    spec.HoldRows
	r       *Recorder
	adapter string
}

// Holds is spec.HoldRows' Holds, recorded.
func (w holdRowsEdge) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	return recorded(ctx, w.r, w.adapter, "holds-read", project, func() ([]spec.StopHold, error) { return w.rows.Holds(ctx, project) })
}

// PutHolds is spec.HoldRows' PutHolds, recorded.
func (w holdRowsEdge) PutHolds(ctx context.Context, holds []spec.StopHold, overStops bool) error {
	project := ""
	if len(holds) > 0 {
		project = holds[0].Project
	}
	_, err := recorded(ctx, w.r, w.adapter, "holds-put", project, func() (struct{}, error) { return struct{}{}, w.rows.PutHolds(ctx, holds, overStops) })
	return err
}

// ReleaseHolds is spec.HoldRows' ReleaseHolds, recorded.
func (w holdRowsEdge) ReleaseHolds(ctx context.Context, project string, agents []string, scope string) ([]string, error) {
	return recorded(ctx, w.r, w.adapter, "holds-release", project, func() ([]string, error) { return w.rows.ReleaseHolds(ctx, project, agents, scope) })
}
