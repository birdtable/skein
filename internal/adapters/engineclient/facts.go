package engineclient

// A fleet's facts on skein-engine's socket: spec.FactRows, the record a
// feeder of the view's files reads from and writes to.

import (
	"context"
	"encoding/json"
	"net/http"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.FactRows = Client{}

// FactsHeld is spec.FactRows' FactsHeld through the engine:
// spec.ErrEngineNotOwned when it does not own the fleet.
func (c Client) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	body, err := json.Marshal(spec.EngineFactsAsk{Contract: spec.DoorVersion, Project: project, ID: id, Read: read})
	if err != nil {
		return transcriptfact.Held{}, false, err
	}
	var got spec.EngineFactsHeld
	if err := c.call(ctx, http.MethodPost, spec.EngineFactsHeldPath, body, &got); err != nil {
		return transcriptfact.Held{}, false, err
	}
	if err := contract(got.Contract); err != nil {
		return transcriptfact.Held{}, false, err
	}
	return got.Held, got.OK, nil
}

// PutFacts is spec.FactRows' PutFacts through the engine, a body the
// engine takes up to spec.EngineFactsMax: spec.ErrEngineNotOwned when it
// does not own the fleet.
func (c Client) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	body, err := json.Marshal(spec.EngineFactsPut{Contract: spec.DoorVersion, Project: project, Notes: notes, Sweeps: sweeps})
	if err != nil {
		return spec.FactRound{}, err
	}
	var got spec.EngineFactsRound
	forget()
	defer forget()
	if err := c.call(ctx, http.MethodPost, spec.EngineFactsPutPath, body, &got); err != nil {
		return spec.FactRound{}, err
	}
	return got.Round, contract(got.Contract)
}
