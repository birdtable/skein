package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/engine"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// probes are machine.toml's [[probe]]s that tell an agent of fleet's roster,
// read as the Engine asks, each run in a folder of skein's own. A machine
// with no probe reads no roster.
func probes(d paths.Dirs) func(fleet string) ([]spec.Probe, error) {
	return func(fleet string) ([]spec.Probe, error) {
		path, err := machine.ConfigPath(d)
		if err != nil {
			return nil, err
		}
		c, err := rostertree.ReadMachine(path)
		if errors.Is(err, machine.ErrNoConfig) || err == nil && len(c.Probes) == 0 {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		e, ok, err := registry.Lookup(d, fleet)
		if err != nil || !ok {
			return nil, err
		}
		f, err := rostertree.LoadRoster(d, e.File)
		if err != nil {
			return nil, fmt.Errorf("%s's skein.toml: %w", fleet, err)
		}
		dir := filepath.Join(d.State, "probe")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		var out []spec.Probe
		for _, p := range c.Probes {
			if _, named := f.Agent(p.Agent); named {
				out = append(out, spec.Probe{Name: p.Name, Argv: p.Command, Dir: dir, Timeout: p.Limit(),
					Agent: p.Agent, Every: p.Interval()})
			}
		}
		return out, nil
	}
}

// wakes is a probe's wake: `skein agent send --held` for the agent, as a person runs
// it, so the start it makes is inside every guard on a start. It runs with
// the fleet's environment and without fleetVar: it is not the fleet's
// worker, and hands what it applies to the Engine as any command does.
func wakes(program string, environ []string) func(context.Context, spec.EngineFleet, string) error {
	return func(ctx context.Context, f spec.EngineFleet, agent string) error {
		env := engine.WorkerEnv(environ, spec.Fleet{Name: f.Name, File: f.File, Env: f.Env}, fleetVar)
		env = slices.DeleteFunc(env, func(kv string) bool { return strings.HasPrefix(kv, fleetVar+"=") })
		return worker.Command(ctx, program, filepath.Dir(f.File), names.Argv(names.Send, agent, "--held", "--file", f.File), env)
	}
}
