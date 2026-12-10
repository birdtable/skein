package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keepingRoute adds the read of each listed fleet's keeping state to mux:
// kept since, or held since after N ends, and its last round.
func keepingRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("GET "+spec.EngineKeepingPath, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, spec.EngineKeeping{Contract: spec.DoorVersion, Fleets: k.Keeping()})
	})
}
