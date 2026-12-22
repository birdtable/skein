package main

// The one launcher skein-plain links is the fake, recorded as cmd/internal/wire
// records each launcher it wires (ruled 1 Nov: the launcher fake is the one
// adapter package it may link). No runtime and no service is wired.

import (
	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the fake, in the shape of cmd/internal/wire's files (X-193)
	recorder := &edges.Recorder{} // records the fake launcher's calls
	// linked from the start, as cmd/internal/wire's wireLaunchers links each launcher
	linked, err := edges.WrapLauncher(recorder, fake.New())
	if err != nil {
		panic(err)
	}
	made := func(spec.LauncherOptions) spec.Launcher {
		w, err := edges.WrapLauncher(recorder, fake.New())
		if err != nil {
			panic(err) // a link that conflicts with one held is a wiring bug
		}
		return w
	}
	if err := spec.Wired.Add(linked.Name(), made, nil); err != nil {
		panic(err)
	}
}
