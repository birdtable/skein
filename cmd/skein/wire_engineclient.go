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

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	if err := edges.Register(edges.EngineDoorLink()); err != nil {
		panic(err)
	}
	// Not recorded: an edge event is a file the hook would write for a
	// question whose answer the engine records.
	hook.Engine = func(d paths.Dirs) spec.EngineHook { return engineclient.HookAt(d.State) }
	cmd.EngineEvents = func(state string) spec.EngineEvents { return engineclient.HookAt(state) }
	cmd.EngineDoor = func(state string) spec.EngineDoor {
		w, err := edges.WrapEngineDoor(engineclient.At(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineTraces = func(state string) spec.EngineTraces { return engineclient.TracesAt(state) }
	cmd.EngineReads = func(state string) spec.EngineReads {
		w, err := edges.WrapEngineReads(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineLedger = func(state string) spec.EngineLedger {
		w, err := edges.WrapEngineLedger(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	anchoring.Door = func(state string) spec.EngineAnchors {
		w, err := edges.WrapEngineAnchors(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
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
	cmd.EngineRestores = func(state string) spec.EngineRestores {
		w, err := edges.WrapEngineRestores(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineExports = func(state string) spec.EngineExports {
		w, err := edges.WrapEngineExports(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineGiven = func(state string) spec.GivenCopies {
		w, err := edges.WrapGivenCopies(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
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
	cmd.EngineHostQueue = func(state string) spec.EngineHostQueue {
		w, err := edges.WrapEngineHostQueue(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
}

// ledgerRecords sends the ledger's lines, each one recorded.
func ledgerRecords(state string) spec.LedgerRecorder {
	w, err := edges.WrapLedgerRecorder(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
	if err != nil {
		panic(err) // the engine door's row, which Register takes again
	}
	return w
}

// ledgerReads reads the ledger, recorded where a read fails: a watch reads
// every two seconds.
func ledgerReads(state string) spec.EngineLedger {
	w, err := edges.WrapEngineLedgerPolled(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
	if err != nil {
		panic(err) // the engine door's row, which Register takes again
	}
	return w
}
