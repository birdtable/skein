package door

// A fleet's stop holds: POST HoldsReadPath reads them, POST HoldsPutPath
// keeps some and POST HoldsReleasePath takes some out, through the fleet's
// one writer, a row the record refuses a 400 and a fleet whose rows keep
// none a 500. Like the launches, they need no owned fleet: a put makes the
// fleet's database where there is none, and a fleet with no database holds
// nobody down.

import (
	"context"
	"errors"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The holds' paths.
const (
	HoldsReadPath    = spec.EngineHoldsReadPath
	HoldsPutPath     = spec.EngineHoldsPutPath
	HoldsReleasePath = spec.EngineHoldsReleasePath
)

// errNoHolds is a fleet whose rows keep no holds.
var errNoHolds = errors.New("this fleet's database keeps no holds")

func holdRows(r Rows) (spec.HoldRows, error) {
	h, ok := r.(spec.HoldRows)
	if !ok {
		return nil, errNoHolds
	}
	return h, nil
}

// holdRoutes adds the holds' read, put and release to mux.
func holdRoutes(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	writeInto(mux, into, HoldsPutPath, maxBody, holdsPutHead, putHolds)
	mux.HandleFunc("POST "+HoldsReadPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineHoldsAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		held, err := readHolds(r.Context(), k, m.Project)
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.HoldsOf(m.Project, held))
	})
	mux.HandleFunc("POST "+HoldsReleasePath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineHoldsRelease
		if !read(w, r, &m, &m.Contract) {
			return
		}
		out, err := releaseHolds(r.Context(), k, m)
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineReleased{Contract: spec.DoorVersion, Agents: out})
	})
}

func holdsPutHead(m *spec.EngineHoldsPut) (contract *int, fleet string) {
	return &m.Contract, m.Project
}

func putHolds(ctx context.Context, r Rows, m *spec.EngineHoldsPut) error {
	h, err := holdRows(r)
	if err != nil {
		return err
	}
	return h.PutHolds(ctx, m.Of(), m.OverStops)
}

// readHolds is the holds of project, none where it has no database.
func readHolds(ctx context.Context, k Keeper, project string) ([]spec.StopHold, error) {
	rows, err := k.Ledger(ctx, project, false)
	if err != nil || rows == nil {
		return nil, err
	}
	h, err := holdRows(rows)
	if err != nil {
		return nil, err
	}
	return h.Holds(ctx, project)
}

// releaseHolds is the agents m releases, none where the fleet has no
// database.
func releaseHolds(ctx context.Context, k Keeper, m spec.EngineHoldsRelease) ([]string, error) {
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return nil, err
	}
	h, err := holdRows(rows)
	if err != nil {
		return nil, err
	}
	return h.ReleaseHolds(ctx, m.Project, m.Agents, m.Scope)
}
