package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's worker is the skein beside skein-engine, with its extension,
// run as `skein engine worker --apply --fleet <roster>`, its lines in the
// fleet's watch log and its environment naming the fleet.
//
// What it costs when this fails: the engine runs a skein of another
// release, or none, and every fleet it owns goes without its rounds.
func TestAFleetsWorkerIsTheSkeinBesideIt(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator), "opt", "skein", "bin")
	for exe, want := range map[string]string{
		filepath.Join(dir, "skein-engine"):     filepath.Join(dir, "skein"),
		filepath.Join(dir, "skein-engine.exe"): filepath.Join(dir, "skein.exe"),
	} {
		if got := beside(exe); got != want {
			t.Errorf("beside %s: %s, want %s", exe, got, want)
		}
	}
	state := filepath.Join(string(filepath.Separator), "s")
	w := workers(paths.Dirs{State: state}, "skein", []string{"HOME=/h"}, nil)
	f := spec.Fleet{Name: "acme", File: filepath.Join(string(filepath.Separator), "acme", "skein.toml")}
	if got, want := w.Args(f), []string{"engine", "worker", "--apply", "--fleet", f.File, "--log", filepath.Join(state, "acme", "watch.log")}; !slices.Equal(got, want) {
		t.Errorf("the worker's line: %q, want %q", got, want)
	}
	if env := w.Env(f); !slices.Contains(env, "SKEIN_ENGINE_FLEET=acme") || !slices.Contains(env, "HOME=/h") {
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
// runs a worker and a page that refuse themselves, over and over.
func TestTheEngineNamesNoAgentToWhatItStarts(t *testing.T) {
	t.Parallel()
	environ := []string{"HOME=/h", "SKEIN_AGENT=builder"}
	d := paths.Dirs{State: filepath.Join(string(filepath.Separator), "s")}
	f := spec.Fleet{Name: "acme", File: "skein.toml", Env: map[string]string{"SKEIN_AGENT": "hub"}}
	for name, env := range map[string][]string{
		"the worker": workers(d, "skein", environ, nil).Env(f),
		"Skein Web":  web(d, "skein", environ, nil).Env(f),
	} {
		if slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "SKEIN_AGENT=") }) || !slices.Contains(env, "HOME=/h") {
			t.Errorf("%s's environment: %q", name, env)
		}
	}
}
