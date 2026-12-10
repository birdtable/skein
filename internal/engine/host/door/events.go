package door

// The write of a fleet's events, a write as rows.go's are, with a body that
// may be larger: an event brings the data too large for its row. As the
// ledger's, it needs no owned fleet: an event is kept for a fleet no watch
// runs. And the write of the machine's events, which no fleet holds.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxEventBody is the most bytes the event call's body may hold: the 64 MiB
// a payload may be, as JSON carries bytes, and the event beside it.
const maxEventBody = 96 << 20

// maxMachineBody is the most bytes the machine events call's body may hold.
const maxMachineBody = 4 << 20

// eventRoute adds the two writes of events to mux, reaching k.
func eventRoute(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	writeInto(mux, into, spec.EngineEventPath, maxEventBody,
		func(m *spec.EngineEvent) (*int, string) { return &m.Contract, m.Event.Project },
		func(ctx context.Context, r Rows, m *spec.EngineEvent) error {
			return r.PutEvent(ctx, m.Event, m.Payload)
		})
	mux.HandleFunc("POST "+spec.EngineMachineEventsPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineMachineEvents
		if !readUpTo(w, r, maxMachineBody, &m, &m.Contract) {
			return
		}
		to, err := k.MachineEvents()
		if err == nil {
			err = to.PutMachineEvents(r.Context(), m.Events)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineDone{Contract: spec.DoorVersion})
	})
}
