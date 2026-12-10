package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.LaunchRows = Client{}

// PutLaunch is spec.LaunchRows': l kept by its fleet's one writer, in
// place of its agent's row.
func (c Client) PutLaunch(ctx context.Context, l spec.Launch) error {
	return c.write(ctx, spec.EngineLaunchPutPath, spec.LaunchOf(l))
}

// Launch is spec.LaunchRows': agent's launch in project, ok false where it
// has none.
func (c Client) Launch(ctx context.Context, project, agent string) (spec.Launch, bool, error) { //nolint:dupl // one read a row, each its own type
	return readRow(ctx, c, spec.EngineLaunchReadPath, spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: project, Name: agent}, func(m *spec.EngineLaunch) (*int, bool) { return &m.Contract, m.Session != "" }, spec.EngineLaunch.Launch)
}

// PutInstance is spec.LaunchRows': in kept by its fleet's one writer, in
// place of its name's row.
func (c Client) PutInstance(ctx context.Context, in spec.Instance) error {
	return c.write(ctx, spec.EngineInstancePutPath, spec.InstanceOf(in))
}

// Instance is spec.LaunchRows': the instance name of project, ok false
// where there is none.
func (c Client) Instance(ctx context.Context, project, name string) (spec.Instance, bool, error) { //nolint:dupl // one read a row, each its own type
	return readRow(ctx, c, spec.EngineInstanceReadPath, spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: project, Name: name}, func(m *spec.EngineInstance) (*int, bool) { return &m.Contract, m.Kind != "" }, spec.EngineInstance.Instance)
}

// readRow is the row ask names, as the door answers it at path, made by
// of: head says where its contract is and whether it names a row.
func readRow[M, R any](ctx context.Context, c Client, path string, ask spec.EngineLaunchAsk, head func(*M) (*int, bool), of func(M) R) (R, bool, error) {
	var got M
	var none R
	contracted, _ := head(&got)
	if err := c.readOne(ctx, path, ask, &got, contracted); err != nil {
		return none, false, err
	}
	if _, ok := head(&got); !ok {
		return none, false, nil
	}
	return of(got), true, nil
}

// readOne reads the row ask names at path into out, its contract held to
// this build's.
func (c Client) readOne(ctx context.Context, path string, ask spec.EngineLaunchAsk, out any, contracted *int) error {
	body, err := json.Marshal(ask)
	if err != nil {
		return err
	}
	if err := c.call(ctx, http.MethodPost, path, body, out); err != nil {
		return err
	}
	return contract(*contracted)
}

var _ spec.InstanceLister = Client{}

// Instances is spec.InstanceLister's: every instance of project, in one
// call.
func (c Client) Instances(ctx context.Context, project string) ([]spec.Instance, error) {
	var got spec.EngineInstances
	if err := c.readOne(ctx, spec.EngineInstanceListPath, spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: project}, &got, &got.Contract); err != nil {
		return nil, err
	}
	out := make([]spec.Instance, 0, len(got.Instances))
	for _, m := range got.Instances {
		out = append(out, m.Instance())
	}
	return out, nil
}
