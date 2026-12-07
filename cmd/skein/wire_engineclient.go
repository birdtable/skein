package main

// skein-engine's socket, as a person's up, start and stop ask it, and as
// the Engine's worker sends its fleet's rows, each request recorded, and as
// a hook asks it.

import (
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	if err := edges.Register(edges.EngineDoorLink()); err != nil {
		panic(err)
	}
	// Not recorded: an edge event is a file the hook would write for a
	// question whose answer the engine records.
	hook.Engine = func(d paths.Dirs) spec.EngineHook { return engineclient.AtSocket(d.State) }
	cmd.EngineDoor = func(state string) spec.EngineDoor {
		w, err := edges.WrapEngineDoor(engineclient.At(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineRows = func(state string) spec.EngineRows {
		w, err := edges.WrapEngineRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
}
