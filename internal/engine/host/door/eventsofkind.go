package door

import (
	"context"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// eventsOfKindRoute answers a POST of a fleet's event rows of one kind in a
// window, a page at a time, oldest first, a list even where it has none. The fleet need not be
// owned, and one with no database has none, which makes none. An ask with
// After and Held is also answered how many rows up to After the fleet holds,
// where its rows can count them.
func eventsOfKindRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineEventsOfKindPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineEventsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Ledger(r.Context(), m.Project, false)
		got, more := []spec.SpoolEvent{}, false
		var held *int
		if err == nil && rows != nil {
			var found []spec.SpoolEvent
			found, more, err = rows.EventPage(r.Context(), m.Project, m.Kind, m.From, m.To, m.After)
			got = append(got, found...)
			if c, ok := rows.(eventCounts); err == nil && ok && m.Held && m.After != nil {
				var n int
				n, err = c.EventsHeld(r.Context(), m.Project, m.Kind, m.From, m.To, *m.After)
				held = &n
			}
		} else if err == nil && m.Held && m.After != nil {
			held = new(int) // no database: none held
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineEventRows{Contract: spec.DoorVersion, Events: got, More: more, Held: held})
	})
}

// eventCounts are Rows' counts of a fleet's event rows up to a cursor.
type eventCounts interface {
	// EventsHeld is how many rows of kind from from to after, after's own
	// among them, are at or before to.
	EventsHeld(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (int, error)
}

// eventPages are Rows' reads of a fleet's event rows a page at a time.
type eventPages interface {
	// EventPage is the page of EventsOfKind after after, from the start when
	// nil, and whether more follow.
	EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error)
}
