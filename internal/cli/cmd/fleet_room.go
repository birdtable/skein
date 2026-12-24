package cmd

import (
	"path/filepath"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// RoomLocker is the machine's lock, set by the binary: nil takes no turn
// on the machine's room, as in a test that sets none, nor among the creates
// of the forge.
var RoomLocker spec.Locker //nolint:gochecknoglobals // the binary's wiring, as EngineRoom

// roomTurn is plan.Deps.Room for this fleet: the machine's turn, its lock
// in the machine's folder of the state folder, with the fleet's own machine
// cap and memory guards, and the Engine's room rows where it answers. The
// machine is named as its rows are (agentrows.Machine), not from fl.Rows,
// which only the worker's own rounds set: a command's crew has none.
func (fl *crew) roomTurn() loop.Take {
	if RoomLocker == nil {
		return nil
	}
	all := fl.guards()
	guards := new(guard.Registry)
	for _, name := range []string{guard.NameMachine, guard.NameMemory} {
		if g, ok := all.Get(name); ok {
			guards.MustAdd(name, g)
		}
	}
	t := loop.RoomTurn{Locker: RoomLocker, Path: filepath.Join(fl.Dirs.State, paths.MachineScope, "room.lock"), Launcher: fl.Launcher,
		Dead: func(agent string) bool { return fl.World.Observed[agent].Dead }, Guards: guards,
		Machine: agentrows.Machine(), Project: fl.Roster.Project, Now: fl.Now}
	if EngineRoom != nil && Engine.Room != nil {
		t.Room = EngineRoom(fl.Dirs.State)
	}
	return t.Take
}
