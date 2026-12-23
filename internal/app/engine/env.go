package engine

// What a fleet's loop runs with: its environment.

import (
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Env is what a login unit carries from environ, where skein's folders are:
// home under the name this system reads it by, each variable set that moves
// one of skein's folders (folderVars), and each of keys set.
func Env(home string, environ []string, keys ...string) map[string]string {
	env := map[string]string{}
	if home != "" {
		env[appdirs.HomeVar] = home
	}
	keys = slices.Concat(folderVars(), keys)
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && v != "" && slices.Contains(keys, k) {
			env[k] = v
		}
	}
	return env
}

// folderVars names the variables that move a folder skein keeps its files in
// on this system, the home's apart. They are Sources' and not appdirs.Vars',
// which names the temp folder's too: a job's or a shell's own temp folder is
// gone while the Engine still runs.
func folderVars() []string {
	f, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		return nil // a system appdirs names no folder on: none moves one
	}
	return slices.DeleteFunc([]string{f.Config, f.State, f.Cache, f.Run, f.Data}, func(v string) bool { return v == "" })
}

// agentVar names the agent whose session a process is.
const agentVar = "SKEIN_AGENT"

// NoAgentEnv is environ with no agent named in it: what the Engine starts is
// nobody's session.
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
