package main

// skein-engine's socket, as a person's up, start and stop ask it, as the
// Engine's worker sends its fleet's rows, as status reads them, and as a
// person's backup asks it, as a hook counts a send and as a wait is kept,
// each request recorded.

import (
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	if err := edges.Register(edges.EngineDoorLink()); err != nil {
		panic(err)
	}
	cmd.EngineDoor = func(state string) spec.EngineDoor {
		w, err := edges.WrapEngineDoor(engineclient.At(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineReads = func(state string) spec.EngineReads {
		w, err := edges.WrapEngineReads(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineBackups = func(state string) spec.EngineBackups {
		w, err := edges.WrapEngineBackups(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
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
	cmd.EngineKept = func(state string) spec.EngineKept {
		w, err := edges.WrapEngineKept(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
}
