package edges

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapBindingRows returns a spec.BindingRows that calls rows through r, one
// edge event per call, its target the fleet. l, the engine door's row, is
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapBindingRows(rows spec.BindingRows, r *Recorder, l Link) (spec.BindingRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return bindingRowsEdge{rows: rows, r: r, adapter: l.Adapter}, nil
}

type bindingRowsEdge struct {
	rows    spec.BindingRows
	r       *Recorder
	adapter string
}

// PutBinding is spec.BindingRows' PutBinding, recorded.
func (w bindingRowsEdge) PutBinding(ctx context.Context, b spec.Binding) error {
	put := func() (struct{}, error) { return struct{}{}, w.rows.PutBinding(ctx, b) }
	_, err := recorded(ctx, w.r, w.adapter, "binding-put", b.Project, put)
	return err
}

// Binding is spec.BindingRows' Binding, recorded.
func (w bindingRowsEdge) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	return recorded(ctx, w.r, w.adapter, "binding-read", project, func() (spec.Binding, error) { return w.rows.Binding(ctx, project, agent) })
}

// MoveBinding is spec.BindingRows' MoveBinding, recorded.
func (w bindingRowsEdge) MoveBinding(ctx context.Context, project, from, to string) error {
	_, err := recorded(ctx, w.r, w.adapter, "binding-move", project, func() (struct{}, error) { return struct{}{}, w.rows.MoveBinding(ctx, project, from, to) })
	return err
}

var _ spec.BindingLister = bindingRowsEdge{}

// Bindings is spec.BindingLister's, recorded, where the rows wrapped list.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w bindingRowsEdge) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	l, ok := w.rows.(spec.BindingLister)
	if !ok {
		return nil, errNoList
	}
	return recorded(ctx, w.r, w.adapter, "binding-list", project, func() ([]spec.Binding, error) { return l.Bindings(ctx, project) })
}

// errNoList is rows that keep no list of their rows.
var errNoList = errors.New("these rows list nothing")
