package engine

// What a fleet's worker runs with: its line and its environment.

import (
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Env is what a login unit carries from environ, where skein's folders are:
// HOME as home, every XDG_ variable set, and each of keys set.
func Env(home string, environ []string, keys ...string) map[string]string {
	env := map[string]string{}
	if home != "" {
		env["HOME"] = home
	}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && v != "" && (strings.HasPrefix(k, "XDG_") || slices.Contains(keys, k)) {
			env[k] = v
		}
	}
	return env
}

// WorkerArgs is skein's line for f's worker: its watch in the foreground on
// its roster, logging to log when it is not "".
func WorkerArgs(f spec.Fleet, log string) []string {
	args := []string{names.Up, "--apply", "--watch", "--foreground", "--file", f.File}
	if log != "" {
		args = append(args, "--log", log)
	}
	return args
}

// WorkerEnv is f's worker's environment: environ, the Engine's own, under
// f's, which the up that handed f over had, and the fleet it is, named in
// fleetVar.
func WorkerEnv(environ []string, f spec.Fleet, fleetVar string) []string {
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		_, own := f.Env[k]
		return own || k == fleetVar
	})
	for _, k := range slices.Sorted(maps.Keys(f.Env)) {
		env = append(env, k+"="+f.Env[k])
	}
	return append(env, fleetVar+"="+f.Name)
}

// Listed is whether f is on the list as it is: its file and its
// environment.
func Listed(list spec.FleetList, f spec.Fleet) (bool, error) {
	have, err := list.Read()
	return slices.ContainsFunc(have, f.Same), err
}
