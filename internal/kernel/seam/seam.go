// Package seam is the one shape every extension point of skein takes: a
// small, ordered registry of named implementations behind an interface,
// filled by the code that wires a command, never by an init function or a
// plugin: a seam, not a framework. docs/extending.md says
// how to add one.
package seam

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Registry is named values of one kind, in the order they were added.
// The order is the one a chain asks them in (openers, status sources).
type Registry[T any] struct {
	names []string
	by    map[string]T
}

// Add puts v under name. A name already taken is an error, never an
// override: two launchers called tmux is a wiring bug.
func (r *Registry[T]) Add(name string, v T) error {
	if name == "" {
		return fmt.Errorf("a %T needs a name", v)
	}
	if r.by == nil {
		r.by = map[string]T{}
	}
	if _, ok := r.by[name]; ok {
		return fmt.Errorf("%q is registered already", name)
	}
	r.names = append(r.names, name)
	r.by[name] = v
	return nil
}

// MustAdd is Add for the wiring a test holds, which panics on a bug.
func (r *Registry[T]) MustAdd(name string, v T) *Registry[T] {
	if err := r.Add(name, v); err != nil {
		panic(err)
	}
	return r
}

// Get is the value under name.
func (r *Registry[T]) Get(name string) (T, bool) {
	v, ok := r.by[name]
	return v, ok
}

// Names are the names, in the order they were added.
func (r *Registry[T]) Names() []string { return slices.Clone(r.names) }

// All are the values, in the order they were added.
func (r *Registry[T]) All() []T {
	out := make([]T, 0, len(r.names))
	for _, n := range r.names {
		out = append(out, r.by[n])
	}
	return out
}

// EdgeRuntimes are the runtimes a hook can reach, by name: skein hook
// <runtime> <event> asks for the one it names.
type EdgeRuntimes struct{ r Registry[spec.EdgeRuntime] }

// Add puts rt under name, as Registry.Add does.
func (e *EdgeRuntimes) Add(name string, rt spec.EdgeRuntime) error { return e.r.Add(name, rt) }

// Runtime is the runtime under name, and an *UnknownRuntimeError for a name
// none was added under.
func (e *EdgeRuntimes) Runtime(name string) (spec.EdgeRuntime, error) {
	if rt, ok := e.r.Get(name); ok {
		return rt, nil
	}
	return nil, &UnknownRuntimeError{Name: name, Known: e.r.Names()}
}

// An UnknownRuntimeError is a runtime name no runtime was added under: a
// hook wired for a runtime this build does not carry.
type UnknownRuntimeError struct {
	Name  string
	Known []string
}

func (e *UnknownRuntimeError) Error() string {
	if len(e.Known) == 0 {
		return fmt.Sprintf("no runtime %q: this build carries none", e.Name)
	}
	return fmt.Sprintf("no runtime %q: this build carries %s", e.Name, strings.Join(e.Known, ", "))
}
