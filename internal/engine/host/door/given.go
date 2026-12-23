package door

// What a Host was last given for a fleet, kept by the fleet's one writer:
// POST GivenPath puts a spec.EngineGiven, its kinds and its machine held to
// spec.Given's Check before the write (a put that is not whole, or names no
// machine, is refused, 400), and
// GET GivenPath?fleet=<project> answers what the fleet holds, a kind it
// holds no row of null, unread.

import (
	"context"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// GivenPath is the given copies' put and read.
const GivenPath = spec.EngineGivenPath

// givenMax is the most bytes a given put's body may hold: every agent's
// whole effective config in one put, 4 to 6 KB each and 70 KB and more where a
// deny list is long. 8 MiB holds 100 agents at 80 KB, past a machine's 50.
const givenMax = 8 << 20

// givenRoutes adds the given copies' put and read to mux, the fleets k owns.
func givenRoutes(mux *http.ServeMux, k Keeper) {
	writeUpTo(mux, k, GivenPath, givenMax, givenHead, putGiven)
	mux.HandleFunc("GET "+GivenPath, func(w http.ResponseWriter, r *http.Request) {
		fleet := r.URL.Query().Get(spec.EngineFleetQuery)
		rows, err := k.Rows(r.Context(), fleet)
		if err != nil {
			refused(w, err)
			return
		}
		g, err := rows.LastGiven(r.Context(), fleet)
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineGivenOf(fleet, g.Unread()))
	})
}

// givenHead is where a put holds its contract, and the fleet it names.
func givenHead(m *spec.EngineGiven) (*int, string) { return &m.Contract, m.Project }

// putGiven writes m's kinds for its fleet as given on its machine, refusing
// a put that is not whole or names no machine.
func putGiven(ctx context.Context, r Rows, m *spec.EngineGiven) error {
	g := m.Given()
	if err := g.Check(m.Project, m.Machine); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return r.PutGiven(ctx, m.Project, m.Machine, g)
}
