package socket

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Upkeep does what one message of spec.DatabaseUpkeep orders for the
// database name, and answers it.
type Upkeep func(ctx context.Context, name string, m spec.DatabaseMessage) spec.DatabaseAnswer

// Orders hands one order of upkeep for the database its path names to upkeep,
// which may be nil: the program does none. An order out of an agent's session
// is refused, and upkeep does not see it: that guards against mistakes, not
// against a program that leaves the header out. LastBackup changes nothing,
// so an agent's doctor may ask it.
func Orders(upkeep Upkeep) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m spec.DatabaseMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(&m); err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: fmt.Sprintf("this order can't be read: %v", err)})
			return
		}
		agent := r.Header.Get(spec.DatabaseAgentHeader)
		switch {
		case !slices.Contains(spec.DatabaseUpkeep(), m.Name):
			refused(w, fmt.Sprintf("%q is no upkeep of skein-database's socket", m.Name))
		case agent != "" && m.Name != "LastBackup":
			refused(w, fmt.Sprintf("%s is a person's to order, and this ran in %s's session: run it from a terminal outside any agent session", m.Name, agent))
		case upkeep == nil:
			refused(w, fmt.Sprintf("%s: this skein-database does no upkeep yet", m.Name))
		default:
			say(w, http.StatusOK, upkeep(r.Context(), r.PathValue(spec.DatabaseAskName), m))
		}
	})
}
