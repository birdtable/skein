package engineclient

// The machine's registry of projects, sent to the socket: spec.ProjectRows,
// each call one request. Where no Engine ever ran there is no socket to ask
// and the registry holds nothing; every other failure to ask is unread,
// never an empty registry (R5).

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.ProjectRows = Client{}

// Projects is spec.ProjectRows': every project the Engine has committed,
// by name. Where no Engine ever ran it is none, and where one did and does
// not answer it is the error, ErrEngineDown.
func (c Client) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	var got spec.EngineProjects
	err := c.ask(ctx, spec.EngineProjectsPath, spec.EngineProjectsAsk{Contract: spec.DoorVersion}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if errors.Is(err, spec.ErrEngineNeverRan) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return got.Projects, nil
}

// PutProject is spec.ProjectRows', as the machine database's one writer
// commits it.
func (c Client) PutProject(ctx context.Context, e spec.ProjectEntry) error {
	return c.write(ctx, spec.EnginePutProjectPath, spec.EnginePutProject{Contract: spec.DoorVersion, Project: e})
}

// ForgetProject is spec.ProjectRows': whether the Engine had the project.
func (c Client) ForgetProject(ctx context.Context, name string) (bool, error) {
	var got spec.EngineForgot
	err := c.count(ctx, spec.EngineForgetProjectPath, spec.EngineForgetProject{Contract: spec.DoorVersion, Name: name}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return false, err
	}
	return got.Gone, nil
}
