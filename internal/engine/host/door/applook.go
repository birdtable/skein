package door

// The calls for when a person last looked at an owned fleet in the app, a row
// of the fleet's database.

import (
	"context"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// appLookRoutes adds the put and the read to mux, reaching k.
func appLookRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, spec.EngineAppLookPath, func(m *spec.EngineAppLook) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAppLook) error {
			if err := spec.CheckAppLook(m.Project, m.At); err != nil {
				return fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
			}
			return r.PutAppLook(ctx, m.Project, m.At)
		})
	ask(mux, k, spec.EngineAppLookedPath, func(m *spec.EngineAppLookAsk) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAppLookAsk) (any, error) {
			at, err := r.AppLooked(ctx, m.Project)
			out := spec.EngineAppLooked{Contract: spec.DoorVersion}
			if !at.IsZero() {
				out.At = &at
			}
			return out, err
		})
}
