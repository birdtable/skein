package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// usageRoute answers a POST of a fleet's tokens, for skein usage: empty
// lists where it has none. The fleet need not be owned, and one with no
// database has none.
func usageRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineUsagePath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.UsageAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Ledger(r.Context(), m.Project, false)
		got := spec.FleetUsage{Agents: []spec.AgentTokens{}, Kinds: []spec.KindTokens{}, Cache: []spec.CacheUse{}, Items: []spec.ItemTokens{}}
		if err == nil && rows != nil {
			got, err = rows.Usage(r.Context(), m)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineUsageRows{Contract: spec.DoorVersion, Usage: got})
	})
}
