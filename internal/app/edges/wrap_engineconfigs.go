package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapConfigRows returns a spec.ConfigRows that calls rows through r, one
// edge event per call, its target the fleet. l, the engine door's row, is
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapConfigRows(rows spec.ConfigRows, r *Recorder, l Link) (spec.ConfigRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return configRowsEdge{rows: rows, r: r, adapter: l.Adapter}, nil
}

type configRowsEdge struct {
	rows    spec.ConfigRows
	r       *Recorder
	adapter string
}

// PutConfig is spec.ConfigRows' PutConfig, recorded.
func (w configRowsEdge) PutConfig(ctx context.Context, c spec.ConfigRow) error {
	keep := func() (bool, error) { return c.Started, w.rows.PutConfig(ctx, c) }
	_, err := recorded(ctx, w.r, w.adapter, "config-put", c.Project, keep)
	return err
}

// Config is spec.ConfigRows' Config, recorded.
func (w configRowsEdge) Config(ctx context.Context, project, agent, kind, key string) (spec.ConfigRow, error) {
	return recorded(ctx, w.r, w.adapter, "config-read", project, func() (spec.ConfigRow, error) { return w.rows.Config(ctx, project, agent, kind, key) })
}

// StartedConfig is spec.ConfigRows' StartedConfig, recorded.
func (w configRowsEdge) StartedConfig(ctx context.Context, project, agent string) (spec.ConfigRow, error) {
	return recorded(ctx, w.r, w.adapter, "config-started", project, func() (spec.ConfigRow, error) { return w.rows.StartedConfig(ctx, project, agent) })
}

// MoveConfigs is spec.ConfigRows' MoveConfigs, recorded.
func (w configRowsEdge) MoveConfigs(ctx context.Context, project, from, to string) error {
	move := func() (string, error) { return to, w.rows.MoveConfigs(ctx, project, from, to) }
	_, err := recorded(ctx, w.r, w.adapter, "config-move", project, move)
	return err
}
