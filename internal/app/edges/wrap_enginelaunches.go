package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapLaunchRows returns a spec.LaunchRows that calls rows through r, one
// edge event per call, its target the fleet. l, the engine door's row, is
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapLaunchRows(rows spec.LaunchRows, r *Recorder, l Link) (spec.LaunchRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return launchRowsEdge{rows: rows, r: r, adapter: l.Adapter}, nil
}

type launchRowsEdge struct {
	rows    spec.LaunchRows
	r       *Recorder
	adapter string
}

// PutLaunch is spec.LaunchRows' PutLaunch, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w launchRowsEdge) PutLaunch(ctx context.Context, l spec.Launch) error {
	_, err := recorded(ctx, w.r, w.adapter, "launch-put", l.Project, func() (struct{}, error) { return struct{}{}, w.rows.PutLaunch(ctx, l) })
	return err
}

// Launch is spec.LaunchRows' Launch, recorded.
func (w launchRowsEdge) Launch(ctx context.Context, project, agent string) (spec.Launch, bool, error) {
	return recordedRow(ctx, w, "launch-read", project, agent, w.rows.Launch)
}

// PutInstance is spec.LaunchRows' PutInstance, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w launchRowsEdge) PutInstance(ctx context.Context, in spec.Instance) error {
	_, err := recorded(ctx, w.r, w.adapter, "instance-put", in.Project, func() (struct{}, error) { return struct{}{}, w.rows.PutInstance(ctx, in) })
	return err
}

// Instance is spec.LaunchRows' Instance, recorded.
func (w launchRowsEdge) Instance(ctx context.Context, project, name string) (spec.Instance, bool, error) {
	return recordedRow(ctx, w, "instance-read", project, name, w.rows.Instance)
}

// recordedRow is read's row of name in project, recorded as op.
func recordedRow[R any](ctx context.Context, w launchRowsEdge, op, project, name string, read func(context.Context, string, string) (R, bool, error)) (R, bool, error) {
	var ok bool
	row, err := recorded(ctx, w.r, w.adapter, op, project, func() (row R, err error) {
		row, ok, err = read(ctx, project, name)
		return row, err
	})
	return row, ok, err
}

var _ spec.InstanceLister = launchRowsEdge{}

// Instances is spec.InstanceLister's, recorded, where the rows wrapped list.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w launchRowsEdge) Instances(ctx context.Context, project string) ([]spec.Instance, error) {
	l, ok := w.rows.(spec.InstanceLister)
	if !ok {
		return nil, errNoList
	}
	return recorded(ctx, w.r, w.adapter, "instance-list", project, func() ([]spec.Instance, error) { return l.Instances(ctx, project) })
}
