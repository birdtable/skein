package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// machineEventsOfKindRoute answers a POST of the machine's event rows, those
// no fleet holds, of one kind or family of kinds (spec.KindAsked) in a
// window, oldest first, a list even where it has none. No fleet need be
// owned for it.
func machineEventsOfKindRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineMachineEventsOfKindPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineMachineEventsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.MachineEventReads()
		got := []spec.SpoolEvent{}
		if err == nil {
			var found []spec.SpoolEvent
			found, err = rows.MachineEventsOfKind(r.Context(), m.Kind, m.From, m.To)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineEventRows{Contract: spec.ContractVersion, Events: got})
	})
}
