package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The skein a fleet's loop starts its agents with is the one beside
// skein-engine; the loop's environment names the fleet, and its panics go to
// the fleet's crash log.
//
// What it costs when this fails: the hooks of every agent a round starts run
// a skein of another release, or none.
func TestAFleetsLoopRunsTheSkeinBesideIt(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator), "opt", "skein", "bin")
	for exe, want := range map[string]string{
		filepath.Join(dir, proc.LocalFileName(spec.EngineProgram)): filepath.Join(dir, proc.LocalFileName(names.Tool)),
	} {
		if got := beside(exe); got != want {
			t.Errorf("beside %s: %s, want %s", exe, got, want)
		}
	}
	state := filepath.Join(string(filepath.Separator), "s")
	w := workers(paths.Dirs{State: state}, []string{"HELD=1"}, nil)
	f := spec.Fleet{Name: "acme", File: filepath.Join(string(filepath.Separator), "acme", "skein.toml")}
	if env := w.Env(f); !slices.Contains(env, "SKEIN_ENGINE_FLEET=acme") || !slices.Contains(env, "HELD=1") {
		t.Errorf("the worker's environment: %q", env)
	}
	if log, err := w.Log(f); err != nil || log != filepath.Join(state, "acme", "watch.crash.log") {
		t.Errorf("the worker's crash log: %s %v", log, err)
	}
}

// Neither the page nor a fleet's worker is told of an agent, whatever the
// Engine's own shell or the up that handed the fleet over named.
//
// What it costs when this fails: an Engine started from an agent's shell
// runs a worker that refuses itself, over and over.
func TestTheEngineNamesNoAgentToWhatItStarts(t *testing.T) {
	t.Parallel()
	environ := []string{"HELD=1", "SKEIN_AGENT=builder"}
	d := paths.Dirs{State: filepath.Join(string(filepath.Separator), "s")}
	f := spec.Fleet{Name: "acme", File: "skein.toml", Env: map[string]string{"SKEIN_AGENT": "hub"}}
	for name, env := range map[string][]string{
		"the worker": workers(d, environ, nil).Env(f),
	} {
		if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "SKEIN_AGENT=") }) || !slices.Contains(env, "HELD=1") {
			t.Errorf("%s's environment: %q", name, env)
		}
	}
}
