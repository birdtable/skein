package main

// skein-engine's socket, as a person's up, start and stop ask it, as the
// Engine's worker sends its fleet's rows, as status reads them, as a
// person's backup and export ask it, as a hook asks it, counts a send and
// as a wait is kept, each request recorded.

import (
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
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
	hook.Engine = func(d paths.Dirs) spec.EngineHook { return engineclient.HookAt(d.State) }
	cmd.EngineEvents = func(state string) spec.EngineEvents { return engineclient.HookAt(state) }
	cmd.EngineDoor = func(state string) spec.EngineDoor {
		return must(edges.WrapEngineDoor(engineclient.At(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineTraces = func(state string) spec.EngineTraces { return engineclient.TracesAt(state) }
	cmd.EngineReads = func(state string) spec.EngineReads {
		return must(edges.WrapEngineReads(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineLedger = func(state string) spec.EngineLedger {
		return must(edges.WrapEngineLedger(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	anchoring.Door = func(state string) spec.EngineAnchors {
		return must(edges.WrapEngineAnchors(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineBackups = func(state string) spec.EngineBackups {
		return must(edges.WrapEngineBackups(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRestores = func(state string) spec.EngineRestores {
		return must(edges.WrapEngineRestores(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineExports = func(state string) spec.EngineExports {
		return must(edges.WrapEngineExports(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineGiven = func(state string) spec.GivenCopies {
		return must(edges.WrapGivenCopies(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRows = func(state string) spec.EngineRows {
		return must(edges.WrapEngineRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineKept = func(state string) spec.EngineKept {
		return must(edges.WrapEngineKept(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineHostQueue = func(state string) spec.EngineHostQueue {
		return must(edges.WrapEngineHostQueue(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
}

// must is a wrapped port, or a panic where the wrap failed: the edge is
// registered above, the same row, and Register takes it again.
func must[T any](w T, err error) T {
	if err != nil {
		panic(err)
	}
	return w
}
