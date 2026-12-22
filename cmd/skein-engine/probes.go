package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/registry"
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
		c, err := machine.ReadConfig(path)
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
		f, err := formation.Load(d, e.File)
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
				out = append(out, spec.Probe{ProbeCmd: spec.ProbeCmd{Name: p.Name, Argv: p.Command, Dir: dir, Timeout: p.Limit()},
					Agent: p.Agent, Every: p.Interval()})
			}
		}
		return out, nil
	}
}
