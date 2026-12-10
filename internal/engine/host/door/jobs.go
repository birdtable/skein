package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobsRoute adds the read of the Engine's background jobs to mux: what each
// is busy with and since when, what waits for it and for how long.
func jobsRoute(mux *http.ServeMux, k Keeper, stats *routeStats) {
	mux.HandleFunc("GET "+spec.EngineJobsPath, func(w http.ResponseWriter, _ *http.Request) {
		jobs := k.Jobs()
		if p, ok := stats.p99(spec.HookAskPath); ok && jobs.HookP99MS == nil {
			jobs.HookP99MS = &p // the hook's answers are in the door table: its p99 is read from there
		}
		answer(w, http.StatusOK, jobs)
	})
}
