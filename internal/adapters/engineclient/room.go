package engineclient

// What the machine's agents and jobs hold of the things it shares, sent to
// the socket: spec.MachineRoom, each call one request.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.MachineRoom = Client{}

// HoldRoom is spec.MachineRoom's, as the machine database's one writer
// commits it.
func (c Client) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	return c.write(ctx, spec.EngineHoldRoomPath, spec.HoldRoomOf(h))
}

// ReleaseRoom is spec.MachineRoom's.
func (c Client) ReleaseRoom(ctx context.Context, machine, resource, holder string) error {
	return c.write(ctx, spec.EngineReleaseRoomPath, spec.EngineReleaseRoom{Contract: spec.ContractVersion,
		Machine: machine, Resource: resource, Holder: holder})
}

// RoomHeld is spec.MachineRoom's: the machine's holdings, the oldest
// first, as the engine has committed them.
func (c Client) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	var got spec.EngineRoom
	err := c.ask(ctx, spec.EngineRoomHeldPath, spec.EngineRoomAsk{Contract: spec.ContractVersion, Machine: machine}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	var out []spec.RoomHolding
	for _, h := range got.Holdings {
		out = append(out, h.Row())
	}
	return out, nil
}
