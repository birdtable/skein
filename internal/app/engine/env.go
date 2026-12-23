package engine

// What a fleet's worker runs with: its line and its environment.

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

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

// WorkerArgs is skein's line for f's worker: engine worker on its roster,
// applying, logging to log when it is not "", and told where it is the first
// since the Engine stopped by itself.
func WorkerArgs(f spec.Fleet, log string) []string {
	args := []string{names.Engine, names.Worker, "--apply", "--roster", f.File}
	if log != "" {
		args = append(args, "--log", log)
	}
	if !f.RestedAt.IsZero() {
		args = append(args, "--rested-at", f.RestedAt.UTC().Format(time.RFC3339Nano))
	}
	return args
}

// agentVar names the agent whose session a process is.
const agentVar = "SKEIN_AGENT"

// NoAgentEnv is environ with no agent named in it: what the Engine starts is
// nobody's session, and engine worker refuses an agent.
func NoAgentEnv(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return k == agentVar
	})
}

// Unset is env with each of keys it has no value for named "": a worker
// handed it runs without that variable, as its caller did, and not with the
// Engine's own (WorkerEnv).
func Unset(env map[string]string, keys ...string) map[string]string {
	for _, k := range keys {
		if _, ok := env[k]; !ok {
			env[k] = ""
		}
	}
	return env
}

// Exact is env, a caller's as Env carries it, with each variable environ sets
// that Env would carry and env does not name named "": a process with
// environ that takes it has the caller's alone of what one is carried, and
// nothing of another caller's.
func Exact(env map[string]string, environ []string, keys ...string) map[string]string {
	carried := slices.Collect(maps.Keys(Env("", environ, keys...)))
	return Unset(maps.Clone(env), carried...)
}

// WorkerEnv is f's worker's environment: environ, the Engine's own, under
// f's, which the up that handed f over had, and the fleet it is, named in
// fleetVar. A variable f names "" is not set.
func WorkerEnv(environ []string, f spec.Fleet, fleetVar string) []string {
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		_, own := f.Env[k]
		return own || k == fleetVar
	})
	for _, k := range slices.Sorted(maps.Keys(f.Env)) {
		if f.Env[k] != "" {
			env = append(env, k+"="+f.Env[k])
		}
	}
	return NoAgentEnv(append(env, fleetVar+"="+f.Name))
}

// Listed is whether f is on the list as it is: its file and its
// environment.
func Listed(ctx context.Context, list spec.FleetList, f spec.Fleet) (bool, error) {
	have, err := list.Read(ctx)
	return slices.ContainsFunc(have, f.Same), err
}
