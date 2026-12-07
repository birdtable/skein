package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// machineEventSumsRoute answers a POST of the sums of the machine's events,
// those no fleet holds, of one kind or family of kinds (spec.KindAsked) in
// a window, latest first, a list even where there are none. No fleet need
// be owned for it.
func machineEventSumsRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineMachineEventSumsPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineMachineEventSumsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		sums, err := k.MachineEventSums()
		got := []spec.EventSum{}
		if err == nil {
			var found []spec.EventSum
			found, err = sums.MachineEventSums(r.Context(), m.Kind, m.From, m.To)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineEventSums{Contract: spec.ContractVersion, Sums: got})
	})
}
