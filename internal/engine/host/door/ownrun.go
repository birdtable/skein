package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownRunRoute answers a GET of the Engine's own run: since when it runs,
// who started it and its last downtime, and what its door has been asked:
// each route's calls by asker, and each process's fleet, Go memory, last
// rounds and last commands served as it said them.
// No fleet need be owned for it.
func ownRunRoute(mux *http.ServeMux, k Keeper, stats *routeStats) {
	mux.HandleFunc("GET "+spec.EngineOwnRunPath, func(w http.ResponseWriter, r *http.Request) {
		run, err := k.OwnRun(r.Context())
		if err != nil {
			refused(w, err)
			return
		}
		for i, p := range run.Processes {
			if m, ok := stats.told(p.PID); ok && p.Role == spec.ProcessChild {
				run.Processes[i].Fleet, run.Processes[i].GoHeapInuse, run.Processes[i].GoSys, run.Processes[i].Rounds = m.Fleet, &m.GoHeapInuse, &m.GoSys, m.Rounds
				run.Processes[i].Served, run.Processes[i].Audit = m.Served, m.Audit
			}
		}
		run.Routes = stats.snapshot()
		answer(w, http.StatusOK, run)
	})
}

// workerMemoryRoute keeps what a worker says of its own Go memory.
func workerMemoryRoute(mux *http.ServeMux, stats *routeStats) {
	mux.HandleFunc("POST "+spec.EngineWorkerMemoryPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineWorkerMemory
		if !read(w, r, &m, &m.Contract) {
			return
		}
		stats.tell(m)
		answer(w, http.StatusOK, spec.EngineUp{Contract: spec.DoorVersion})
	})
}
