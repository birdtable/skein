package engineclient

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.BindingRows = Client{}

// PutBinding is spec.BindingRows': b kept by its fleet's one writer, in
// place of its agent's row.
func (c Client) PutBinding(ctx context.Context, b spec.Binding) error {
	return c.write(ctx, spec.EngineBindingPutPath, spec.BindingOf(b))
}

// Binding is spec.BindingRows': agent's binding in project,
// spec.ErrNoBinding where it has none. A socket that does not answer is
// unread, never none.
func (c Client) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	var got spec.EngineBinding
	if err := c.readOne(ctx, spec.EngineBindingReadPath, spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: project, Name: agent}, &got, &got.Contract); err != nil {
		return spec.Binding{}, err
	}
	if !got.Found {
		return spec.Binding{}, spec.ErrNoBinding
	}
	return got.Binding, nil
}

// MoveBinding is spec.BindingRows': from's binding becomes to's, by the
// fleet's one writer.
func (c Client) MoveBinding(ctx context.Context, project, from, to string) error {
	return c.write(ctx, spec.EngineBindingMovePath, spec.EngineBindingMove{Contract: spec.DoorVersion, Project: project, From: from, To: to})
}

var _ spec.BindingLister = Client{}

// Bindings is spec.BindingLister's: every binding of project, in one call.
// A socket that does not answer is an error, every binding unread, never
// none.
func (c Client) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	var got spec.EngineBindings
	if err := c.readOne(ctx, spec.EngineBindingListPath, spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: project}, &got, &got.Contract); err != nil {
		return nil, err
	}
	return got.Bindings, nil
}
