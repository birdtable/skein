package hosting

// What a fleet's running agents hold of this machine, kept after each round:
// memory and a login for each that runs, released for one the round read as
// not running. An agent the round could not read keeps what it holds, and so
// does one gone from the roster until a round reads everything.

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type roomKey struct{ resource, holder string }

// Room is a spec.RoomKeeper. A holding kept already, of the same amount, is
// not written again.
func Room(ctx context.Context, room spec.MachineRoom, r spec.RoomRound) error {
	held, err := room.RoomHeld(ctx, r.Machine)
	if err != nil {
		return err
	}
	kept := map[roomKey]int64{}
	for _, h := range held {
		kept[roomKey{h.Resource, h.Holder}] = h.Amount
	}
	var errs []error
	running := map[string]bool{}
	for _, s := range r.Sights {
		running[s.Agent] = s.State == spec.AgentRunning
		if s.State != spec.AgentRunning {
			continue
		}
		holder := spec.RoomHolder(r.Project, s.Agent)
		for resource, amount := range map[string]int64{spec.RoomMemory: r.Memory, spec.RoomLogin: 1} {
			if had, ok := kept[roomKey{resource, holder}]; ok && had == amount {
				continue
			}
			errs = append(errs, room.HoldRoom(ctx, spec.RoomHolding{Machine: r.Machine, Resource: resource, Holder: holder,
				Project: r.Project, Amount: amount, Since: r.At}))
		}
	}
	for _, h := range held {
		if h.Project != r.Project || h.Resource == spec.RoomJobSlot {
			continue
		}
		agent := strings.TrimPrefix(h.Holder, spec.RoomHolder(r.Project, ""))
		runs, read := running[agent]
		if (read && !runs) || (r.Whole && !slices.Contains(r.Roster, agent)) {
			errs = append(errs, room.ReleaseRoom(ctx, r.Machine, h.Resource, h.Holder))
		}
	}
	return errors.Join(errs...)
}
