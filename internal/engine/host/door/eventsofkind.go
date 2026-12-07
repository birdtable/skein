package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// eventsOfKindRoute answers a POST of a fleet's event rows of one kind in a
// window, oldest first, a list even where it has none. The fleet need not be
// owned, and one with no database has none, which makes none.
func eventsOfKindRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineEventsOfKindPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineEventsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Ledger(m.Project, false)
		got := []spec.SpoolEvent{}
		if err == nil && rows != nil {
			var found []spec.SpoolEvent
			found, err = rows.EventsOfKind(r.Context(), m.Project, m.Kind, m.From, m.To)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineEventRows{Contract: spec.ContractVersion, Events: got})
	})
}
