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
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/birdtable/go-files/appdirs"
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

// Over is ctx carrying the environment it has, its folder with it, and vars
// over it, a variable named "" taken out: a Command's, which names what its
// caller had set and unset. A name takes out each that differs from it only
// in case, as Lookup finds one: Windows writes Path.
func Over(ctx context.Context, vars map[string]string) (context.Context, error) {
	e, err := From(ctx)
	if err != nil {
		return ctx, err
	}
	list := slices.DeleteFunc(e.List(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		for name := range vars {
			if strings.EqualFold(k, name) {
				return true
			}
		}
		return false
	})
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		v := vars[k]
		if k == "" || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(v, 0) {
			return ctx, fmt.Errorf("%q is no variable an environment can hold", k)
		}
		if v != "" {
			list = append(list, k+"="+v)
		}
	}
	return With(ctx, e.dir, list), nil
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
	if e, ok := ctx.Value(key{}).(Env); ok {
		return e, nil
	}
	return Own()
}

// Own is the process's own environment, for a command a person runs, which
// has no context to carry one: ErrNotCarried after MustBeCarried.
func Own() (Env, error) {
	if mustCarry.Load() {
		return Env{}, ErrNotCarried
	}
	return Env{}, nil
}

// Carried is whether e is one a context carried (With), and not the process's.
func (e Env) Carried() bool { return e.own }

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

// Only is each of names the environment sets, "NAME=value", for a child that
// is handed no more of it. Two of names that differ in case alone are one
// variable where the environment holds one: it is handed on once, under the
// name it is set by, else the first of them, since Windows keeps the last of
// two spellings and a person's own was lost.
func (e Env) Only(names ...string) []string {
	held := map[string]bool{}
	for _, kv := range e.List() {
		k, _, _ := strings.Cut(kv, "=")
		held[k] = true
	}
	list := []string{}
	for i, k := range names {
		again := func(n string) bool { return strings.EqualFold(n, k) }
		if !held[k] && (slices.ContainsFunc(names[:i], again) || slices.ContainsFunc(names, func(n string) bool { return held[n] && again(n) })) {
			continue
		}
		if v, ok := e.Lookup(k); ok && !strings.ContainsRune(v, 0) {
			list = append(list, k+"="+v)
		}
	}
	return list
}

// Home is the person's home folder, as os.UserHomeDir reads it: "" where the
// environment names none.
func (e Env) Home() string { return e.Get(appdirs.HomeVar) }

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
