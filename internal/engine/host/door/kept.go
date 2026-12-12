package door

// The calls for the CI waits and the probes' states an owned fleet's database keeps, held as the
// writes of its rows are (rows.go), and for the count of a send, which the
// machine's database keeps, so no fleet needs to be owned for it.

import (
	"context"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptRoutes adds the calls to mux, reaching k.
func keptRoutes(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineSentPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineSent
		if !read(w, r, &m, &m.Contract) {
			return
		}
		sends, err := k.Sends()
		var n int
		if err == nil {
			n, err = sends.CountSend(r.Context(), m.Count())
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineSentCount{Contract: spec.DoorVersion, Before: n})
	})
	ask(mux, k, spec.EngineWaitsPath, func(m *spec.EngineWaitsAsk) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineWaitsAsk) (any, error) {
			ws, err := r.Waits(ctx, m.Project)
			if ws == nil {
				ws = []spec.Wait{}
			}
			return spec.EngineWaits{Contract: spec.DoorVersion, Rows: ws}, err
		})
	ask(mux, k, spec.EngineProbesPath, func(m *spec.EngineProbesAsk) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineProbesAsk) (any, error) {
			ps, err := r.Probes(ctx, m.Project)
			if ps == nil {
				ps = []spec.ProbeState{}
			}
			return spec.EngineProbes{Contract: spec.DoorVersion, Rows: ps}, err
		})
	write(mux, k, spec.EngineProbePath, func(m *spec.EngineProbe) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineProbe) error {
			if err := m.State.Check(); err != nil {
				return fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
			}
			return r.PutProbe(ctx, m.Project, m.State)
		})
	head := func(m *spec.EngineWait) (*int, string) { return &m.Contract, m.Project }
	write(mux, k, spec.EngineWaitPath, head, func(ctx context.Context, r Rows, m *spec.EngineWait) error {
		if err := m.Wait.Check(); err != nil {
			return fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
		}
		return r.PutWait(ctx, m.Project, m.Wait)
	})
	write(mux, k, spec.EngineWaitDonePath, head, func(ctx context.Context, r Rows, m *spec.EngineWait) error {
		return r.RemoveWait(ctx, m.Project, m.Wait)
	})
}

// ask is write for a call with an answer of its own: do's, once the fleet
// the message names is found among k's.
func ask[M any](mux *http.ServeMux, k Keeper, path string, head func(*M) (contract *int, fleet string), do func(context.Context, Rows, *M) (any, error)) {
	askUpTo(mux, k, path, maxBody, head, do)
}
