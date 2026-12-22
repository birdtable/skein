// Package environ is the environment a fleet's work runs in, its variables and
// its folder, carried by its context: what an adapter reads a variable from,
// looks a program up on, and starts a child with. One process may work for
// several fleets, each with the environment of the person who handed it over,
// so none of them is the process's own. A context that carries none is the process's, as a command
// a person runs is.
package environ

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// From is the environment ctx carries, the process's own where it carries
// none.
func From(ctx context.Context) Env {
	e, _ := ctx.Value(key{}).(Env) //nolint:errcheck // the zero Env is the process's own
	return e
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
// in (R8). own is that one's lookup of the same name on the process's PATH,
// for an Env that is the process's: written there with the name in it, it is
// where gate/runs.txt's check reads which program the package starts. A PATH
// folder that is not an absolute path is passed over: what it
// names depends on where the process stands, which is no fleet's.
func (e Env) LookPath(name string, own func() (string, error), look func(string) (string, error)) (string, error) {
	if !e.own {
		return own()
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
