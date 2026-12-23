package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownRunRoute answers a GET of the Engine's own run: since when it runs,
// who started it and its last downtime, and what its door has been asked:
// each route's calls by asker.
// No fleet need be owned for it.
func ownRunRoute(mux *http.ServeMux, k Keeper, stats *routeStats) {
	mux.HandleFunc("GET "+spec.EngineOwnRunPath, func(w http.ResponseWriter, r *http.Request) {
		run, err := k.OwnRun(r.Context())
		if err != nil {
			refused(w, err)
			return
		}
		run.Routes = stats.snapshot()
		answer(w, http.StatusOK, run)
	})
}
