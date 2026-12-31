package engineclient

// What the machine's agents and jobs hold of the things it shares, sent to
// the socket: spec.MachineRoom, each call one request.

import (
	"context"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.MachineRoom = Client{}

// HoldRoom is spec.MachineRoom's, as the machine database's one writer
// commits it.
func (c Client) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	return c.write(ctx, spec.EngineHoldRoomPath, spec.HoldRoomOf(h))
}

// ReleaseRoom is spec.MachineRoom's, made for a step that was left too: the
// place its start claimed is let go.
func (c Client) ReleaseRoom(ctx context.Context, machine, resource, holder string) error {
	return c.commit(ctx, spec.EngineReleaseRoomPath, spec.EngineReleaseRoom{Contract: spec.DoorVersion,
		Machine: machine, Resource: resource, Holder: holder})
}

// RoomHeld is spec.MachineRoom's: the machine's holdings, the oldest
// first, as the engine has committed them.
func (c Client) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	var got spec.EngineRoom
	err := c.ask(ctx, spec.EngineRoomHeldPath, spec.EngineRoomAsk{Contract: spec.DoorVersion, Machine: machine}, &got)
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

// DatabaseSizes is spec.DatabaseSizes' read: the machine's databases'
// sizes from since's day on, by database and the oldest day first.
func (c Client) DatabaseSizes(ctx context.Context, machine string, since time.Time) ([]spec.DatabaseSize, error) {
	var got spec.EngineSizes
	err := c.ask(ctx, spec.EngineDatabaseSizesPath, spec.EngineSizesAsk{Contract: spec.DoorVersion, Machine: machine, Since: since}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	return got.Sizes, nil
}

// DatabaseSchemas is spec.DatabaseSchemasReader's: the layout of each
// database the Engine knows, as it held them when asked.
func (c Client) DatabaseSchemas(ctx context.Context) ([]spec.HeldSchema, error) {
	var got spec.EngineSchemas
	err := c.call(ctx, http.MethodGet, spec.EngineDatabaseSchemasPath, nil, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil {
		return nil, err
	}
	return got.Schemas, nil
}
