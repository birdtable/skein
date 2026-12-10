package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownRunRoute answers a GET of the Engine's own run: since when it runs,
// who started it and its last downtime. No fleet need be owned for it.
func ownRunRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("GET "+spec.EngineOwnRunPath, func(w http.ResponseWriter, r *http.Request) {
		run, err := k.OwnRun(r.Context())
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, run)
	})
}
