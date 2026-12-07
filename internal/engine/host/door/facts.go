package door

// What a fleet's record holds of the files its feeders read: POST
// spec.EngineFactsHeldPath asks where it holds one, and POST
// spec.EngineFactsPutPath writes what they read since, a body of up to
// spec.EngineFactsMax. A fleet whose database keeps no facts is refused.

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// errNoFacts is a fleet whose database keeps no facts.
var errNoFacts = errors.New("this fleet's database keeps no facts")

// factRoutes adds the facts' read and write to mux, the fleets k owns.
func factRoutes(mux *http.ServeMux, k Keeper) {
	askUpTo(mux, k, spec.EngineFactsHeldPath, maxBody, func(m *spec.EngineFactsAsk) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineFactsAsk) (any, error) {
			f, err := factsOf(r)
			if err != nil {
				return nil, err
			}
			held, ok, err := f.FactsHeld(ctx, m.Project, m.ID, m.Read)
			return spec.EngineFactsHeld{Contract: spec.ContractVersion, Held: held, OK: ok}, err
		})
	askUpTo(mux, k, spec.EngineFactsPutPath, spec.EngineFactsMax, func(m *spec.EngineFactsPut) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineFactsPut) (any, error) {
			f, err := factsOf(r)
			if err != nil {
				return nil, err
			}
			round, err := f.PutFacts(ctx, m.Project, m.Notes, m.Sweeps)
			return spec.EngineFactsRound{Contract: spec.ContractVersion, Round: round}, err
		})
}

// factsOf is r as it keeps facts.
func factsOf(r Rows) (spec.FactRows, error) {
	f, ok := r.(spec.FactRows)
	if !ok {
		return nil, fmt.Errorf("%w: %T", errNoFacts, r)
	}
	return f, nil
}

// askUpTo is ask of a body of at most limit bytes.
func askUpTo[M any](mux *http.ServeMux, k Keeper, path string, limit int64, head func(*M) (contract *int, fleet string), do func(context.Context, Rows, *M) (any, error)) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var m M
		contract, _ := head(&m)
		if !readUpTo(w, r, limit, &m, contract) {
			return
		}
		_, fleet := head(&m) // read since the body was
		rows, err := k.Rows(fleet)
		var got any
		if err == nil {
			got, err = do(r.Context(), rows, &m)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, got)
	})
}
