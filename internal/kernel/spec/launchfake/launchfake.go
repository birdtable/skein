// Package launchfake is a fleet's launches and instances in memory, for
// tests.
package launchfake

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Launches is spec.LaunchRows in memory, safe for goroutines. Its zero
// value holds nothing; a row missing what the store would refuse it for is
// spec.ErrRefusedRow, as the store's.
type Launches struct {
	mu        sync.Mutex
	launches  map[[2]string]spec.Launch
	instances map[[2]string]spec.Instance
}

var _ spec.LaunchRows = (*Launches)(nil)

// PutLaunch keeps l in place of its agent's row.
func (f *Launches) PutLaunch(_ context.Context, l spec.Launch) error { //nolint:dupl // one put a row, each its own type and refusal
	if l.Project == "" || l.Agent == "" || l.Session == "" || l.At.IsZero() {
		return fmt.Errorf("%w: a launch names its fleet, agent, session and time: %+v", spec.ErrRefusedRow, l)
	}
	l.At = l.At.UTC()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launches = keep(f.launches, [2]string{l.Project, l.Agent}, l)
	return nil
}

// Launch is agent's row in project.
func (f *Launches) Launch(_ context.Context, project, agent string) (spec.Launch, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.launches[[2]string{project, agent}]
	return l, ok, nil
}

// PutInstance keeps in in place of its name's row.
func (f *Launches) PutInstance(_ context.Context, in spec.Instance) error { //nolint:dupl // one put a row, each its own type and refusal
	if in.Project == "" || in.Name == "" || in.Kind == "" || in.At.IsZero() {
		return fmt.Errorf("%w: an instance names its fleet, name, kind and time: %+v", spec.ErrRefusedRow, in)
	}
	in.At = in.At.UTC()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.instances = keep(f.instances, [2]string{in.Project, in.Name}, in)
	return nil
}

// keep is rows with row in place of key's, made where rows is nil.
func keep[R any](rows map[[2]string]R, key [2]string, row R) map[[2]string]R {
	if rows == nil {
		rows = map[[2]string]R{}
	}
	rows[key] = row
	return rows
}

// Instance is name's row in project.
func (f *Launches) Instance(_ context.Context, project, name string) (spec.Instance, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	in, ok := f.instances[[2]string{project, name}]
	return in, ok, nil
}

var _ spec.InstanceLister = (*Launches)(nil)

// Instances is every instance of project, by name.
func (f *Launches) Instances(_ context.Context, project string) ([]spec.Instance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []spec.Instance
	for k, in := range f.instances {
		if k[0] == project {
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
