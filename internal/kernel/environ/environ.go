// Package environ is the environment a fleet's work runs in, its variables and
// its folder, carried by its context: what an adapter reads a variable from,
// looks a program up on, and starts a child with. One process may work for
// several fleets, each with the environment of the person who handed it over,
// so none of them is the process's own. A context that carries none is the
// process's, as a command a person runs is, and an error in a process of
// several fleets (MustBeCarried).
package environ

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
)

type key struct{}

// Env is an environment, read only. The zero Env is the process's own, read
// at each call.
type Env struct {
	own  bool // vars is the environment, and the process's is not read
	vars []string
	dir  string
}

// With is ctx carrying dir, an absolute path, as the folder of what runs
// under it, and vars, each "NAME=value", as its whole environment.
func With(ctx context.Context, dir string, vars []string) context.Context {
	return context.WithValue(ctx, key{}, Env{own: true, vars: slices.Clone(vars), dir: dir})
}

// ErrNotCarried is work of a process of several fleets whose context says no
// fleet's environment.
var ErrNotCarried = errors.New("no fleet's environment is carried here, and this process works for several: its own would run the program in another's config home and account")

// mustCarry is whether this process works for several fleets.
var mustCarry atomic.Bool //nolint:gochecknoglobals // what the process is, said once as it starts

// MustBeCarried says that this process works for several fleets: from now
// on a context that carries no environment is ErrNotCarried, where it was
// the process's own. The process's own work carries one too (With). undo is
// a test's.
func MustBeCarried() (undo func()) {
	mustCarry.Store(true)
	return func() { mustCarry.Store(false) }
}

// Several is whether this process works for several fleets (MustBeCarried).
func Several() bool { return mustCarry.Load() }

// From is the environment ctx carries, or where it carries none the
// process's own, which is ErrNotCarried after MustBeCarried.
func From(ctx context.Context) (Env, error) {
	e, ok := ctx.Value(key{}).(Env)
	if !ok && mustCarry.Load() {
		return Env{}, ErrNotCarried
	}
	return e, nil
}

// Dir is the folder a child given none of its own starts in, "" for the
// process's, as exec takes it.
func (e Env) Dir() string { return e.dir }

// List is the environment, each "NAME=value", for a child's.
func (e Env) List() []string {
	if !e.own {
		return os.Environ() //nolint:forbidigo // the one read of the process's environment for a child, where no fleet's is carried
	}
	return slices.Clone(e.vars)
}

// Lookup is name's value and whether it is set, the last where the list
// names it twice, as a child reads it. Where no name matches as written, one
// that differs in case answers: Windows writes Path.
func (e Env) Lookup(name string) (string, bool) {
	if !e.own {
		return os.LookupEnv(name) //nolint:forbidigo // the one read of a process's variable, where no fleet's environment is carried
	}
	folded, found := "", false
	for _, kv := range slices.Backward(e.vars) {
		k, v, ok := strings.Cut(kv, "=")
		switch {
		case !ok:
		case k == name:
			return v, true
		case !found && strings.EqualFold(k, name):
			folded, found = v, true
		}
	}
	return folded, found
}

// Get is name's value, "" where it is not set.
func (e Env) Get(name string) string {
	v, _ := e.Lookup(name)
	return v
}

// LookPath is the full path of the program name on this environment's PATH,
// found by look, exec.LookPath, which the one that starts the program hands
// in (R8). A PATH folder that is not an absolute path is passed over: what it
// names depends on where the process stands, which is no fleet's.
func (e Env) LookPath(name string, look func(string) (string, error)) (string, error) {
	if !e.own {
		return look(name)
	}
	if filepath.Base(name) != name {
		return "", fmt.Errorf("%q is a path, not a program's name", name)
	}
	for _, dir := range filepath.SplitList(e.Get("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p, err := look(filepath.Join(dir, name)); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%q is in no folder of the fleet's PATH: %w", name, fs.ErrNotExist)
}
