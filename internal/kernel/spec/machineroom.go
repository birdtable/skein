package spec

import (
	"context"
	"fmt"
	"time"
)

// The things a machine's agents and jobs share: machine_room.resource.
const (
	RoomMemory  = "memory"
	RoomJobSlot = "job_slot"
	RoomLogin   = "login"
)

// A RoomHolding is one holder of one shared thing on a machine: one row of
// the record's machine_room. Amount is bytes of memory, or 1; "" Project
// is no fleet's.
type RoomHolding struct {
	Machine  string
	Resource string // RoomMemory, RoomJobSlot or RoomLogin
	Holder   string // the agent or the job holding it
	Project  string
	Amount   int64
	Since    time.Time
}

// RoomHolder is the holder an agent of project holds room as: the record's
// key has no project, and two fleets may each have an agent of one name.
func RoomHolder(project, agent string) string { return project + "/" + agent }

// A RoomRound is what one round of a fleet says its agents take of this
// machine: Sights, what it read of each, and Roster, every agent it has.
// Whole is whether the round read everything. Memory is the bytes one
// running agent is taken to need.
type RoomRound struct {
	Project, Machine string
	At               time.Time
	Whole            bool
	Memory           int64
	Roster           []string
	Sights           []AgentSight
}

// A RoomKeeper writes to room what the round r says its fleet holds.
type RoomKeeper func(ctx context.Context, room MachineRoom, r RoomRound) error

// Check refuses a holding the record would not keep, as ErrRefusedRow: one
// with no machine, holder or time, a thing the machine does not share, or
// a negative amount.
func (h RoomHolding) Check() error {
	switch {
	case h.Machine == "" || h.Holder == "" || h.Since.IsZero():
		return fmt.Errorf("%w: a holding names its machine, its holder and since when: %+v", ErrRefusedRow, h)
	case h.Resource != RoomMemory && h.Resource != RoomJobSlot && h.Resource != RoomLogin:
		return fmt.Errorf("%w: a machine shares memory, a job slot or a login, not %q", ErrRefusedRow, h.Resource)
	case h.Amount < 0:
		return fmt.Errorf("%w: %s holds %d of %s", ErrRefusedRow, h.Holder, h.Amount, h.Resource)
	}
	return nil
}

// MachineRoom is what a machine's agents and jobs hold of the things it
// shares, kept in the machine's database. HoldRoom writes over the row of
// h's machine, resource and holder, and a holding kept already keeps its
// Since, so a hold said again each round changes nothing; ReleaseRoom
// removes the one row, nil where there is none; RoomHeld is the machine's
// holdings, the oldest first.
type MachineRoom interface {
	HoldRoom(ctx context.Context, h RoomHolding) error
	ReleaseRoom(ctx context.Context, machine, resource, holder string) error
	RoomHeld(ctx context.Context, machine string) ([]RoomHolding, error)
}

// The socket's calls on the machine's room.
const (
	EngineHoldRoomPath    = "/machine-room/hold"
	EngineReleaseRoomPath = "/machine-room/release"
	EngineRoomHeldPath    = "/machine-room/held"
)

// EngineHoldRoom writes one machine_room row: the fields of RoomHolding.
type EngineHoldRoom struct {
	Contract int       `json:"contract"`
	Machine  string    `json:"machine"`
	Resource string    `json:"resource"`
	Holder   string    `json:"holder"`
	Project  string    `json:"project,omitempty"`
	Amount   int64     `json:"amount"`
	Since    time.Time `json:"since"`
}

// HoldRoomOf is the message that writes h, of this binary's contract.
func HoldRoomOf(h RoomHolding) EngineHoldRoom {
	return EngineHoldRoom{Contract: ContractVersion, Machine: h.Machine, Resource: h.Resource, Holder: h.Holder,
		Project: h.Project, Amount: h.Amount, Since: h.Since}
}

// Row is m's machine_room row.
func (m EngineHoldRoom) Row() RoomHolding {
	return RoomHolding{Machine: m.Machine, Resource: m.Resource, Holder: m.Holder, Project: m.Project, Amount: m.Amount, Since: m.Since}
}

// EngineReleaseRoom removes the machine_room row of Holder's Resource on
// Machine.
type EngineReleaseRoom struct {
	Contract int    `json:"contract"`
	Machine  string `json:"machine"`
	Resource string `json:"resource"`
	Holder   string `json:"holder"`
}

// EngineRoomAsk asks for Machine's holdings.
type EngineRoomAsk struct {
	Contract int    `json:"contract"`
	Machine  string `json:"machine"`
}

// EngineRoom answers EngineRoomAsk: the holdings, the oldest first, each as
// the message that writes it.
type EngineRoom struct {
	Contract int              `json:"contract"`
	Holdings []EngineHoldRoom `json:"holdings"`
}
