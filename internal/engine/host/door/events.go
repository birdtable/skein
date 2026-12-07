package door

// The write of an owned fleet's events, a write as rows.go's are, with a
// body that may be larger: an event brings the data too large for its row.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxEventBody is the most bytes the event call's body may hold: the 64 MiB
// a payload may be, as JSON carries bytes, and the event beside it.
const maxEventBody = 96 << 20

// eventRoute adds the write of an event to mux, reaching k.
func eventRoute(mux *http.ServeMux, k Keeper) {
	writeUpTo(mux, k, spec.EngineEventPath, maxEventBody,
		func(m *spec.EngineEvent) (*int, string) { return &m.Contract, m.Event.Project },
		func(ctx context.Context, r Rows, m *spec.EngineEvent) error {
			return r.PutEvent(ctx, m.Event, m.Payload)
		})
}
