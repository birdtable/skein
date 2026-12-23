package door

import (
	"context"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// lastHooksRoute answers a POST of a fleet's last hook event per session, a
// list even where it has none. The fleet need not be owned, and one with no
// database has none, which makes none.
func lastHooksRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineLastHooksPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.LastHooksAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Ledger(r.Context(), m.Project, false)
		got := []spec.LastHook{}
		if err == nil && rows != nil {
			var found []spec.LastHook
			found, err = rows.LastHooks(r.Context(), m)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineLastHookRows{Contract: spec.DoorVersion, Hooks: got})
	})
}

// eventReads are Rows' reads of a fleet's event rows.
type eventReads interface {
	// EventsOfKind are the fleet project's event rows of kind from from to
	// to, inclusive, oldest first, as they have committed.
	EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error)
	spec.LastHookRows
	spec.UsageRows  // a fleet's tokens, for skein fleet usage (usage.go)
	spec.ReportRows // a fleet's span, for the morning report (report.go)
}
