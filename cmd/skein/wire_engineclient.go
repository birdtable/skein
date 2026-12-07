package main

// skein-engine's socket, as a person's up, start and stop ask it, as the
// Engine's worker sends its fleet's rows, as status reads them, as a
// person's backup and export ask it, and as a hook asks it, each request
// recorded.

import (
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// machineEvents is where the recorder's own events go. Not recorded: the
// record of this send would be another event to send.
func machineEvents(state string) spec.MachineEvents { return engineclient.HookAt(state) }

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	if err := edges.Register(edges.EngineDoorLink()); err != nil {
		panic(err)
	}
	// Not recorded: an edge event is a file the hook would write for a
	// question whose answer the engine records.
	hook.Engine = func(d paths.Dirs) spec.EngineHook { return engineclient.HookAt(d.State) }
	cmd.EngineEvents = func(state string) spec.EngineEvents { return engineclient.HookAt(state) }
	cmd.EngineDoor = func(state string) spec.EngineDoor {
		return wrapped(edges.WrapEngineDoor(engineclient.At(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineTraces = func(state string) spec.EngineTraces { return engineclient.TracesAt(state) }
	cmd.EngineReads = func(state string) spec.EngineReads {
		return wrapped(edges.WrapEngineReads(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineLedger = func(state string) spec.EngineLedger {
		return wrapped(edges.WrapEngineLedger(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	anchoring.Door = func(state string) spec.EngineAnchors {
		return wrapped(edges.WrapEngineAnchors(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineBackups = func(state string) spec.EngineBackups {
		return wrapped(edges.WrapEngineBackups(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRestores = func(state string) spec.EngineRestores {
		return wrapped(edges.WrapEngineRestores(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineExports = func(state string) spec.EngineExports {
		return wrapped(edges.WrapEngineExports(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineGiven = func(state string) spec.GivenCopies {
		return wrapped(edges.WrapGivenCopies(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRows = func(state string) spec.EngineRows {
		return wrapped(edges.WrapEngineRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineHostQueue = func(state string) spec.EngineHostQueue {
		return wrapped(edges.WrapEngineHostQueue(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
}

// wrapped is an edge's wrapper. Its row is registered above and Register
// takes it again, so a refusal is a mistake in this file.
func wrapped[T any](w T, err error) T {
	if err != nil {
		panic(err)
	}
	return w
}
