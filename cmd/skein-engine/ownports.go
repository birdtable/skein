package main

// The bindings, the configs, the launch records and the given copies as this
// process's own code reaches them: from the fleets' databases it holds open
// (inprocess.go), never over its own socket. Each answers as the door's route
// does: a read of a fleet with no database finds nothing and makes none, and
// a binding is read or written after the fleet's unsent events. Another state
// folder's rows are its Engine's, reached over its socket.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.BindingRows    = (*ownRows)(nil)
	_ spec.BindingLister  = (*ownRows)(nil)
	_ spec.ConfigRows     = (*ownRows)(nil)
	_ spec.LaunchRows     = (*ownRows)(nil)
	_ spec.InstanceLister = (*ownRows)(nil)
	_ spec.GivenCopies    = (*ownRows)(nil)
)

var (
	errNoBindings = errors.New("this fleet's database keeps no bindings")
	errNoConfigs  = errors.New("this fleet's database keeps no configs")
	errNoLaunches = errors.New("this fleet's database keeps no launches")
	errNoGiven    = errors.New("this fleet's database keeps no given copies")
)

// wirePorts is the way to these rows for the fleets under state, in place of
// the socket the two programs' shared wiring gives.
func wirePorts(rows *ownRows, state string) {
	bound.Use(func(at string) (spec.BindingRows, error) {
		if at == state {
			return rows, nil
		}
		return engineclient.AtSocket(at), nil
	})
	configrecord.Use(func(at string) (spec.ConfigRows, error) {
		if at == state {
			return rows, nil
		}
		return engineclient.AtSocket(at), nil
	})
	cmd.EngineLaunches = func(at string) spec.LaunchRows {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
	cmd.EngineGiven = func(at string) spec.GivenCopies {
		if at == state {
			return rows
		}
		return engineclient.AtSocket(at)
	}
}

// PutBinding is spec.BindingRows'.
func (r *ownRows) PutBinding(ctx context.Context, b spec.Binding) error {
	r.taken(ctx, b.Project)
	p, ok, err := part[spec.BindingRows](ctx, r, b.Project, true, errNoBindings)
	if !ok {
		return err
	}
	return p.PutBinding(ctx, b)
}

// Binding is spec.BindingRows'.
func (r *ownRows) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	r.taken(ctx, project)
	p, ok, err := part[spec.BindingRows](ctx, r, project, false, errNoBindings)
	if !ok {
		if err == nil {
			err = spec.ErrNoBinding
		}
		return spec.Binding{}, err
	}
	return p.Binding(ctx, project, agent)
}

// MoveBinding is spec.BindingRows'.
func (r *ownRows) MoveBinding(ctx context.Context, project, from, to string) error {
	r.taken(ctx, project)
	p, ok, err := part[spec.BindingRows](ctx, r, project, true, errNoBindings)
	if !ok {
		return err
	}
	return p.MoveBinding(ctx, project, from, to)
}

// Bindings is spec.BindingLister's.
func (r *ownRows) Bindings(ctx context.Context, project string) ([]spec.Binding, error) {
	r.taken(ctx, project)
	p, ok, err := part[spec.BindingLister](ctx, r, project, false, errNoBindings)
	if !ok {
		return nil, err
	}
	return p.Bindings(ctx, project)
}

// PutConfig is spec.ConfigRows'.
func (r *ownRows) PutConfig(ctx context.Context, c spec.ConfigRow) error {
	p, ok, err := part[spec.ConfigRows](ctx, r, c.Project, true, errNoConfigs)
	if !ok {
		return err
	}
	return p.PutConfig(ctx, c)
}

// Config is spec.ConfigRows'; no kind and no key ask for the config agent
// was last started with, as the door reads them.
func (r *ownRows) Config(ctx context.Context, project, agent, kind, key string) (spec.ConfigRow, error) {
	if kind == "" && key == "" {
		return r.StartedConfig(ctx, project, agent)
	}
	p, ok, err := part[spec.ConfigRows](ctx, r, project, false, errNoConfigs)
	if !ok {
		if err == nil {
			err = spec.ErrNoConfig
		}
		return spec.ConfigRow{}, err
	}
	return p.Config(ctx, project, agent, kind, key)
}

// StartedConfig is spec.ConfigRows'.
func (r *ownRows) StartedConfig(ctx context.Context, project, agent string) (spec.ConfigRow, error) {
	p, ok, err := part[spec.ConfigRows](ctx, r, project, false, errNoConfigs)
	if !ok {
		if err == nil {
			err = spec.ErrNoConfig
		}
		return spec.ConfigRow{}, err
	}
	return p.StartedConfig(ctx, project, agent)
}

// MoveConfigs is spec.ConfigRows'.
func (r *ownRows) MoveConfigs(ctx context.Context, project, from, to string) error {
	p, ok, err := part[spec.ConfigRows](ctx, r, project, true, errNoConfigs)
	if !ok {
		return err
	}
	return p.MoveConfigs(ctx, project, from, to)
}

// PutLaunch is spec.LaunchRows'.
func (r *ownRows) PutLaunch(ctx context.Context, l spec.Launch) error {
	p, ok, err := part[spec.LaunchRows](ctx, r, l.Project, true, errNoLaunches)
	if !ok {
		return err
	}
	return p.PutLaunch(ctx, l)
}

// Launch is spec.LaunchRows'.
func (r *ownRows) Launch(ctx context.Context, project, agent string) (spec.Launch, bool, error) { //nolint:dupl // one read a row, each its own type
	p, ok, err := part[spec.LaunchRows](ctx, r, project, false, errNoLaunches)
	if !ok {
		return spec.Launch{}, false, err
	}
	return p.Launch(ctx, project, agent)
}

// PutInstance is spec.LaunchRows'.
func (r *ownRows) PutInstance(ctx context.Context, in spec.Instance) error {
	p, ok, err := part[spec.LaunchRows](ctx, r, in.Project, true, errNoLaunches)
	if !ok {
		return err
	}
	return p.PutInstance(ctx, in)
}

// Instance is spec.LaunchRows'.
func (r *ownRows) Instance(ctx context.Context, project, name string) (spec.Instance, bool, error) { //nolint:dupl // one read a row, each its own type
	p, ok, err := part[spec.LaunchRows](ctx, r, project, false, errNoLaunches)
	if !ok {
		return spec.Instance{}, false, err
	}
	return p.Instance(ctx, project, name)
}

// Instances is spec.InstanceLister's.
func (r *ownRows) Instances(ctx context.Context, project string) ([]spec.Instance, error) {
	p, ok, err := part[spec.InstanceLister](ctx, r, project, false, errNoLaunches)
	if !ok {
		return nil, err
	}
	return p.Instances(ctx, project)
}

// PutGiven is spec.GivenCopies'.
func (r *ownRows) PutGiven(ctx context.Context, project, machine string, g spec.Given) error {
	p, ok, err := part[spec.GivenCopies](ctx, r, project, true, errNoGiven)
	if !ok {
		return err
	}
	return p.PutGiven(ctx, project, machine, g)
}

// LastGiven is spec.GivenCopies'.
func (r *ownRows) LastGiven(ctx context.Context, project string) (spec.Given, error) {
	p, ok, err := part[spec.GivenCopies](ctx, r, project, false, errNoGiven)
	if !ok {
		return spec.Given{}, err
	}
	return p.LastGiven(ctx, project)
}
