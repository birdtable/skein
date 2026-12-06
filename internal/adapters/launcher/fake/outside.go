package fake

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Outside is the sessions skein did not start that the test gave f, by
// project; OutsideUnread set answers unread instead, never an empty list (R5).
func (f *Launcher) Outside(_ context.Context, project string) ([]spec.Outside, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("outside", project); err != nil {
		return nil, err
	}
	if f.OutsideUnread {
		return nil, spec.OutsideUnread(f.Name())
	}
	return slices.Clone(f.Outsiders[project]), nil
}

// AddOutside gives f a session skein did not start, in project, under key
// and name: Outside lists it, and Close refuses it (R2).
func (f *Launcher) AddOutside(project, key, name string) spec.Handle {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Outsiders == nil {
		f.Outsiders = map[string][]spec.Outside{}
	}
	f.Outsiders[project] = append(f.Outsiders[project], spec.Outside{Launcher: f.Name(), Key: key, Name: name})
	return spec.Handle{Launcher: f.Name(), Key: key, Version: spec.HandleVersion}
}

func (f *Launcher) outsideAll() []spec.Outside {
	var all []spec.Outside
	for _, outs := range f.Outsiders {
		all = append(all, outs...)
	}
	return all
}
