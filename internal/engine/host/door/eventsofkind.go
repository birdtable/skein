package door

import (
	"context"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// eventsOfKindRoute answers a POST of a fleet's event rows of one kind in a
// window, a page at a time, oldest first, a list even where it has none. The fleet need not be
// owned, and one with no database has none, which makes none.
func eventsOfKindRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineEventsOfKindPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineEventsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Ledger(r.Context(), m.Project, false)
		got, more := []spec.SpoolEvent{}, false
		if err == nil && rows != nil {
			var found []spec.SpoolEvent
			found, more, err = rows.EventPage(r.Context(), m.Project, m.Kind, m.From, m.To, m.After)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineEventRows{Contract: spec.DoorVersion, Events: got, More: more})
	})
}

// eventPages are Rows' reads of a fleet's event rows a page at a time.
type eventPages interface {
	// EventPage is the page of EventsOfKind after after, from the start when
	// nil, and whether more follow.
	EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error)
}
