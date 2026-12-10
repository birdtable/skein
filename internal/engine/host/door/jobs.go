package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobsRoute adds the read of the Engine's background jobs to mux: what each
// is busy with and since when, what waits for it and for how long.
func jobsRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("GET "+spec.EngineJobsPath, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, k.Jobs())
	})
}
