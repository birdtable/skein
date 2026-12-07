package main

// skein-engine's socket, as a person's up, start and stop ask it, each
// request recorded.

import (
	"fmt"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	if err := edges.Register(edges.EngineDoorLink()); err != nil {
		panic(err)
	}
	cmd.EngineDoor = func(d paths.Dirs) spec.EngineDoor {
		at, err := sockets(d) // where skein-engine listens too: one place for both
		if err != nil {
			err = fmt.Errorf("the folder of its socket could not be had: %w", err)
		}
		w, err := edges.WrapEngineDoor(engineclient.Ask(at, err), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
}
