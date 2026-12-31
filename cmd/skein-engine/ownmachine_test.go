package main

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ownMachine is a machine's database that keeps one holding.
type ownMachine struct {
	process.Machine
	spec.MachineRoom
}

func (m ownMachine) Room() (spec.MachineRoom, error) { return m.MachineRoom, nil }

// The Engine's own state folder's room is reached in its own process, with no
// socket to ask: none listens here. Before the machine's database is handed
// over, a read is unread and never empty (R5).
//
// What it costs when this fails: a loop asks its own Engine over its socket,
// which keeps no data once its read routes are gone.
func TestTheEnginesOwnRoomNeedsNoSocket(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	state := isolate.TempDir(t)
	rows := &ownRows{}
	t.Cleanup(wireMachine(rows, state))
	if _, err := cmd.EngineRoom(state).RoomHeld(t.Context(), "box"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("before the database is handed over: %v, want the engine not up", err)
	}
	room := &contract.Kept{}
	rows.handMachine(ownMachine{MachineRoom: room})
	held := spec.RoomHolding{Machine: "box", Resource: spec.RoomMemory, Holder: "acme/hub", Amount: 1, Since: time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)}
	if err := cmd.EngineRoom(state).HoldRoom(t.Context(), held); err != nil {
		t.Fatalf("the hold: %v", err)
	}
	if got, err := cmd.EngineRoom(state).RoomHeld(t.Context(), "box"); err != nil || len(got) != 1 || got[0].Holder != "acme/hub" {
		t.Errorf("box's room: %+v, %v", got, err)
	}
}
