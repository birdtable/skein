package wire

// skein-engine's socket, as a person's up, start and stop ask it, as the
// Engine's worker sends its fleet's rows and takes its Commands, as its
// watch keeps its notices, as status reads them, as a person's backup and
// export ask it, as a hook asks it, and as a send is counted and a wait
// kept, each request but the hook's
// recorded.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/facts/selfprofile"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/view/read"
)

// machineSums is the read of the sums of the machine's events, recorded as
// every request is: the read is one more call in a later read's sums. A
// machine with no database is asked nothing.
func machineSums(state string) spec.MachineEventSums {
	return linked(edges.WrapMachineEventSums(engineclient.MachineSumsAt(state), recorder, edges.EngineDoorLink()))
}

// machineEvents is where the recorder's own events go. Not recorded: the
// record of this send would be another event to send.
func machineEvents(state string) spec.MachineEvents { return engineclient.HookAt(state) }

func wireEngineclient() {
	if err := edges.Register(edges.EngineDoorLink()); err != nil {
		panic(err)
	}
	// Not recorded: an edge event is a file the hook would write for a
	// question whose answer the engine records.
	hook.Engine = func(d paths.Dirs) spec.EngineHook { return engineclient.HookAt(d.State) }
	hook.Traces = func(state string) spec.EngineTraces { return engineclient.TracesAt(state) }
	cmd.EngineAnswering = func(ctx context.Context, state string) (int, error) { return engineclient.HookAt(state).Answering(ctx) }
	cmd.EngineEvents = func(state string) spec.EngineEvents { return engineclient.HookAt(state) }
	// Recorded at its opening: a stream is one request held open for the
	// watch's life, so its edge event is the engine's answer, not each Moved.
	cmd.EngineStream = func(state string) spec.EngineStream {
		return linked(edges.WrapEngineStream(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	registry.Up = func(ctx context.Context, d paths.Dirs) error { // a registry write starts the Engine its rows live in
		return cmd.BringUp(ctx, d, cmd.EngineDoor(d.State))
	}
	cmd.EngineDoor = func(state string) spec.EngineDoor {
		return linked(edges.WrapEngineDoor(engineclient.At(state), recorder, edges.EngineDoorLink()))
	}
	cmd.OtherEngineDoor = func(state string, door int) spec.EngineDoor {
		return linked(edges.WrapEngineDoor(engineclient.AtDoor(state, door), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineCommands = func(state string) spec.EngineCommands {
		return linked(edges.WrapEngineCommands(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineTraces = func(state string) spec.EngineTraces { return engineclient.TracesAt(state) }
	cmd.MarkEngineRestart, cmd.EndEngineRestart, cmd.ClearEngineRestart = engineclient.MarkRestart, engineclient.EndRestart, engineclient.ClearRestart
	doctor.EngineSums = machineSums
	cmd.EngineLooks = func(state string) spec.EngineLook {
		return linked(edges.WrapEngineLook(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineLogs = func(state string) spec.EngineLogs {
		w, err := edges.WrapEngineLogs(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
		if err != nil {
			panic(err) // registered above, the same row: Register takes it again
		}
		return w
	}
	cmd.EngineProfiler = cmd.EngineProfiles{Ask: selfprofile.Ask, Wait: selfprofile.Wait, Busy: selfprofile.ErrBusy, CPU: selfprofile.CPU, Before: selfprofile.Before, After: selfprofile.After}
	cmd.EngineReads = func(state string) spec.EngineReads {
		return linked(edges.WrapEngineReads(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineUsage = func(state string) spec.EngineUsage {
		return linked(edges.WrapEngineUsage(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineReport = func(state string) spec.EngineReport {
		return linked(edges.WrapEngineReport(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineLedger = func(state string) spec.EngineLedger {
		return linked(edges.WrapEngineLedger(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	anchoring.Door = func(state string) spec.EngineAnchors {
		return linked(edges.WrapEngineAnchors(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineBackups = func(state string) spec.EngineBackups {
		return linked(edges.WrapEngineBackups(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRestores = func(state string) spec.EngineRestores {
		return linked(edges.WrapEngineRestores(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineExports = func(state string) spec.EngineExports {
		return linked(edges.WrapEngineExports(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineGiven = func(state string) spec.GivenCopies {
		return linked(edges.WrapGivenCopies(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRows = func(state string) spec.EngineRows {
		return linked(edges.WrapEngineRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineKept = func(state string) spec.EngineKept {
		return linked(edges.WrapEngineKept(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineHostQueue = func(state string) spec.EngineHostQueue {
		return linked(edges.WrapEngineHostQueue(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineLaunches = func(state string) spec.LaunchRows {
		return linked(edges.WrapLaunchRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	spec.RegisterProjectRows(func(state string) spec.ProjectRows {
		return linked(edges.WrapProjectRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	})
	spec.RegisterHolds(func(state string) spec.HoldRows {
		return linked(edges.WrapHoldRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	})
	cmd.EngineReadings = func(state string) cmd.ReadingRows {
		return linked(edges.WrapEngineReadings(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineShown = func(state string) spec.ShownAgents {
		return linked(edges.WrapShownAgents(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	spec.RegisterReadings(func(state string) spec.Readings {
		return linked(edges.WrapEngineReadings(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	})
	cmd.EngineNotices = func(state string) spec.Notices {
		return linked(edges.WrapNotices(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineRoom = func(state string) spec.MachineRoom {
		return linked(edges.WrapMachineRoom(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineSizes = func(state string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
		r := linked(edges.WrapDatabaseSizeReader(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
		return func(ctx context.Context, since time.Time) ([]spec.DatabaseSize, error) {
			return r.DatabaseSizes(ctx, event.LocalMachine(), since)
		}
	}
	cmd.EngineSchemas = func(state string) spec.DatabaseSchemasReader {
		return linked(edges.WrapDatabaseSchemasReader(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineJobHistory = func(state string) spec.JobHistory {
		return linked(edges.WrapJobHistory(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	read.FactRows = func(state string) spec.FactHolds { // the view reads the record; the fleet's worker feeds it
		return linked(edges.WrapFactRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	cmd.EngineFacts = func(state string) spec.FactRows {
		return linked(edges.WrapFactRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
	}
	read.Machine = event.LocalMachine
}

// ledgerRecords sends the ledger's lines, each one recorded.
func ledgerRecords(state string) spec.LedgerRecorder {
	return linked(edges.WrapLedgerRecorder(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
}

// ledgerReads reads the ledger, recorded where a read fails: a watch reads
// every two seconds.
func ledgerReads(state string) spec.EngineLedger {
	return linked(edges.WrapEngineLedgerPolled(engineclient.AtSocket(state), recorder, edges.EngineDoorLink()))
}

// linked is a wrapper of a client of the engine's socket, as its edges.Wrap
// returned it: init registered the engine door's row, which Register takes
// again, so err is nil.
func linked[P any](w P, err error) P {
	if err != nil {
		panic(err)
	}
	return w
}

// bindingRows is the fleets' bindings, through skein-engine's socket for
// the state folder state, each call recorded.
func bindingRows(state string) (spec.BindingRows, error) {
	return edges.WrapBindingRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
}

// configRows is the configs the fleets' starts kept, through skein-engine's
// socket for the state folder state, each call recorded.
func configRows(state string) (spec.ConfigRows, error) {
	return edges.WrapConfigRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
}

// inboxRows is the fleets' inbox tables, through skein-engine's socket for
// the state folder state, each note held, handed or dropped recorded, and
// each read that fails.
func inboxRows(state, _ string) (spec.InboxRows, error) {
	return edges.WrapInboxRows(engineclient.AtSocket(state), recorder, edges.EngineDoorLink())
}
