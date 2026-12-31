package spec

import (
	"context"
	"errors"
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
	Slot     RoomSlot // what a RoomJobSlot row says more
}

// RoomSlot is what a job slot's row says beside its RoomHolding: a queue's
// own row, whose Holder is the queue's name and whose Amount is how many
// slots it has, or one that holds a slot of it (Amount 1) or waits for one
// (0). The slots' files are the truth; the Engine's host alone writes these
// rows, when what it read of them changed (MachineSlots).
//
// The row's Since says since when it holds or waits, and of a queue's own row
// when its slots or its Unread last changed, never when it was read. That is
// the queue's own row's to say, for every row of the queue: ReadSince is since
// when the Engine that runs has read the queue without a break. So the rows
// are what is so now where Unread is "" and ReadSince is not before that
// Engine's start, and unread otherwise, never none.
type RoomSlot struct {
	Queue string
	// Number is the slot held, from 0, or SlotWaits.
	Number    int
	Job       string // the job asked for, one of a pool's where Queue is a pool
	Agent     string
	Kind      string
	Priority  int
	PID       int
	Command   string // masked; SlotUnread where its holder can't be read
	ReadSince time.Time
	Unread    string
}

// SlotWaits is the Number of a row that holds no slot.
const SlotWaits = -1

// OfQueue is whether h is a queue's own row.
func (h RoomHolding) OfQueue() bool {
	return h.Resource == RoomJobSlot && h.Slot.Queue != "" && h.Holder == h.Slot.Queue
}

// Same is whether h and o are one row that says the same, their times to the
// microsecond, as the database keeps them.
func (h RoomHolding) Same(o RoomHolding) bool {
	same := func(a, b time.Time) bool { return a.Truncate(time.Microsecond).Equal(b.Truncate(time.Microsecond)) }
	if !same(h.Since, o.Since) || !same(h.Slot.ReadSince, o.Slot.ReadSince) {
		return false
	}
	h.Since, h.Slot.ReadSince = o.Since, o.Slot.ReadSince
	return h == o
}

// A SlotQueue is one queue of the machine's job slots as it was read: how
// many slots it has and who holds and waits, or why it could not be read.
type SlotQueue struct {
	Name   string
	Slots  int
	Status SlotStatus
	Unread string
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
	case (h.Resource == RoomJobSlot) != (h.Slot.Queue != ""):
		return fmt.Errorf("%w: a job slot's row names its queue, and no other does: %+v", ErrRefusedRow, h)
	}
	return nil
}

// CheckHeld is Check for HoldRoom, which writes no job slot: those rows have
// one writer (MachineSlots).
func (h RoomHolding) CheckHeld() error {
	return errors.Join(CheckReleased(h.Resource), h.Check())
}

// CheckReleased refuses a resource HoldRoom and ReleaseRoom do not write.
func CheckReleased(resource string) error {
	if resource == RoomJobSlot {
		return fmt.Errorf("%w: who holds a job slot is read from its files by the Engine, and is told by nobody", ErrRefusedRow)
	}
	return nil
}

// CheckSlots refuses rows ShowSlots would not keep whole, as ErrRefusedRow:
// one of another machine or thing, one Check refuses, or a holder twice.
func CheckSlots(machine string, rows []RoomHolding) error {
	seen := map[string]bool{}
	for _, h := range rows {
		if err := h.Check(); err != nil {
			return err
		}
		if h.Machine != machine || h.Resource != RoomJobSlot || seen[h.Holder] {
			return fmt.Errorf("%w: %s's job slots are its own, each holder once: %+v", ErrRefusedRow, machine, h)
		}
		seen[h.Holder] = true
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

// MachineSlots is the machine's job slot rows, kept in the machine's
// database beside its room, whose RoomHeld reads them. ShowSlots makes them
// rows, all of them at once: a row that says the same is not written, and
// one not among rows goes.
type MachineSlots interface { //nolint:iface // port: the store implements it and engine/host/process writes through it, outside spec
	ShowSlots(ctx context.Context, machine string, rows []RoomHolding) error
}

// The socket's calls on the machine's room.
const (
	EngineHoldRoomPath    = "/machine-room/hold"
	EngineReleaseRoomPath = "/machine-room/release"
	EngineRoomHeldPath    = "/machine-room/held"
)

// EngineHoldRoom writes one machine_room row: the fields of RoomHolding. A
// job slot's, which has a Slot, is only ever answered (EngineRoom).
type EngineHoldRoom struct {
	Contract int       `json:"contract"`
	Machine  string    `json:"machine"`
	Resource string    `json:"resource"`
	Holder   string    `json:"holder"`
	Project  string    `json:"project,omitempty"`
	Amount   int64     `json:"amount"`
	Since    time.Time `json:"since"`

	Slot *EngineRoomSlot `json:"slot,omitempty"`
}

// EngineRoomSlot is a job slot's row's RoomSlot.
type EngineRoomSlot struct {
	Queue     string    `json:"queue"`
	Number    int       `json:"number"` // -1 where it holds none
	Job       string    `json:"job,omitempty"`
	Agent     string    `json:"agent,omitempty"`
	Kind      string    `json:"kind,omitempty"`
	Priority  int       `json:"priority"`
	PID       int       `json:"pid,omitempty"`
	Command   string    `json:"command,omitempty"`
	ReadSince time.Time `json:"read_since,omitzero"`
	Unread    string    `json:"unread,omitempty"`
}

// HoldRoomOf is the message that writes h, of this binary's contract.
func HoldRoomOf(h RoomHolding) EngineHoldRoom {
	m := EngineHoldRoom{Contract: DoorVersion, Machine: h.Machine, Resource: h.Resource, Holder: h.Holder,
		Project: h.Project, Amount: h.Amount, Since: h.Since}
	if h.Slot != (RoomSlot{}) {
		s := EngineRoomSlot(h.Slot)
		m.Slot = &s
	}
	return m
}

// Row is m's machine_room row.
func (m EngineHoldRoom) Row() RoomHolding {
	h := RoomHolding{Machine: m.Machine, Resource: m.Resource, Holder: m.Holder, Project: m.Project, Amount: m.Amount, Since: m.Since}
	if m.Slot != nil {
		h.Slot = RoomSlot(*m.Slot)
	}
	return h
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
