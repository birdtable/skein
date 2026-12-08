package door

// The calls on what the machine's agents and jobs hold of the things it
// shares, which the machine's database keeps, so no fleet needs to be owned
// for them: a holding kept, released, and the machine's read.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// roomRoutes adds the room's three calls to mux, reaching k's room.
func roomRoutes(mux *http.ServeMux, k Keeper) {
	inMachine(mux, k.Room, spec.EngineHoldRoomPath, func(m *spec.EngineHoldRoom) *int { return &m.Contract },
		func(ctx context.Context, r spec.MachineRoom, m *spec.EngineHoldRoom) (any, error) {
			return spec.EngineDone{Contract: spec.ContractVersion}, r.HoldRoom(ctx, m.Row())
		})
	inMachine(mux, k.Room, spec.EngineReleaseRoomPath, func(m *spec.EngineReleaseRoom) *int { return &m.Contract },
		func(ctx context.Context, r spec.MachineRoom, m *spec.EngineReleaseRoom) (any, error) {
			return spec.EngineDone{Contract: spec.ContractVersion}, r.ReleaseRoom(ctx, m.Machine, m.Resource, m.Holder)
		})
	inMachine(mux, k.Room, spec.EngineRoomHeldPath, func(m *spec.EngineRoomAsk) *int { return &m.Contract },
		func(ctx context.Context, r spec.MachineRoom, m *spec.EngineRoomAsk) (any, error) {
			held, err := r.RoomHeld(ctx, m.Machine)
			out := spec.EngineRoom{Contract: spec.ContractVersion, Holdings: []spec.EngineHoldRoom{}}
			for _, h := range held {
				out.Holdings = append(out.Holdings, spec.HoldRoomOf(h))
			}
			return out, err
		})
}

// inMachine answers a POST at path of the message M, read and held to the
// contract as every call's is, with what do answers from the part of the
// machine's database open gives, or its refusal.
func inMachine[P, M any](mux *http.ServeMux, open func() (P, error), path string, contract func(*M) *int, do func(context.Context, P, *M) (any, error)) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var m M
		if !read(w, r, &m, contract(&m)) {
			return
		}
		part, err := open()
		var out any
		if err == nil {
			out, err = do(r.Context(), part, &m)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, out)
	})
}
