package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapMachineRoom returns a spec.MachineRoom that calls room through r, one
// edge event per call, its target the machine.
func WrapMachineRoom(room spec.MachineRoom, r *Recorder, l Link) (spec.MachineRoom, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return roomEdge{room: room, r: r, adapter: l.Adapter}, nil
}

type roomEdge struct {
	room    spec.MachineRoom
	r       *Recorder
	adapter string
}

func (w roomEdge) call(ctx context.Context, op, machine string, do func() error) error {
	return w.r.CallContext(ctx, w.adapter, op, machine, func() (Sent, error) { return Sent{}, do() })
}

// HoldRoom is spec.MachineRoom's HoldRoom, recorded.
func (w roomEdge) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	return w.call(ctx, "room-hold", h.Machine, func() error { return w.room.HoldRoom(ctx, h) })
}

// ReleaseRoom is spec.MachineRoom's ReleaseRoom, recorded.
func (w roomEdge) ReleaseRoom(ctx context.Context, machine, resource, holder string) error {
	return w.call(ctx, "room-release", machine, func() error { return w.room.ReleaseRoom(ctx, machine, resource, holder) })
}

// RoomHeld is spec.MachineRoom's RoomHeld, recorded.
func (w roomEdge) RoomHeld(ctx context.Context, machine string) (held []spec.RoomHolding, err error) {
	err = w.call(ctx, "room-held", machine, func() error {
		held, err = w.room.RoomHeld(ctx, machine)
		return err
	})
	return held, err
}
