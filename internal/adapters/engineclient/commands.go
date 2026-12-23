package engineclient

// The Command call, both sides: a command hands its Command on and waits
// for what was done (spec.EngineDoor's Apply and Applied), and the
// fleet's worker waits for the next Command and says what it did
// (spec.EngineCommands).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

var _ spec.EngineCommands = Client{}

// Apply hands m to its fleet's worker through the engine and answers the
// id it was given: spec.ErrEngineNoWorker where the engine has none to
// hand it to, or does not serve the call.
func (c Client) Apply(ctx context.Context, m spec.EngineCommand) (spec.EngineQueued, error) {
	m.Contract = spec.DoorVersion
	body, err := json.Marshal(m)
	if err != nil {
		return spec.EngineQueued{}, err
	}
	var q spec.EngineQueued
	if err := step.Act(ctx, func(ctx context.Context) error {
		_, err := c.exchange(ctx, http.MethodPost, spec.EngineApplyPath, body, 0, map[int]any{http.StatusOK: &q})
		return err
	}); err != nil {
		return spec.EngineQueued{}, err
	}
	return q, contract(q.Contract)
}

// Applied waits up to wait for what was done with the Command id: false
// where it is not done yet, its Actions then the ones done so far, which it
// answers with as soon as there is one it has not said.
func (c Client) Applied(ctx context.Context, id string, wait time.Duration) (spec.EngineApplied, bool, error) {
	var (
		a spec.EngineApplied
		q spec.EngineQueued
	)
	path := spec.EngineAppliedPath + "/" + url.PathEscape(id) + "?wait=" + wait.String()
	status, err := c.exchange(ctx, http.MethodGet, path, nil, wait, map[int]any{http.StatusOK: &a, http.StatusAccepted: &q})
	if err != nil || status != http.StatusOK {
		return spec.EngineApplied{Actions: q.Landed}, false, err
	}
	return a, true, contract(a.Contract)
}

// Pending waits up to wait for the next Command for fleet, or the engine's
// word that the fleet is kept or not where that is not what kept says:
// false where neither came.
func (c Client) Pending(ctx context.Context, fleet string, kept bool, wait time.Duration) (spec.EngineCommand, bool, error) {
	var m spec.EngineCommand
	path := spec.EnginePendingPath + "?" + url.Values{spec.EngineFleetQuery: {fleet}, spec.EngineKeptQuery: {strconv.FormatBool(kept)}, "wait": {wait.String()}}.Encode()
	status, err := c.exchange(ctx, http.MethodGet, path, nil, wait, map[int]any{http.StatusOK: &m, http.StatusNoContent: nil})
	if err != nil || status != http.StatusOK {
		return spec.EngineCommand{}, false, err
	}
	return m, true, contract(m.Contract)
}

// Landed says what the worker did so far with its Command id, as an act of
// ctx's step: a step that was left says no more on the way, and Done, which
// it owes, tells it all.
func (c Client) Landed(ctx context.Context, id string, so []spec.EngineAction) error {
	body, err := json.Marshal(spec.EngineLanded{Contract: spec.DoorVersion, ID: id, Actions: so})
	if err != nil {
		return err
	}
	return step.Act(ctx, func(ctx context.Context) error { return c.told(ctx, spec.EngineLandedPath, body) })
}

// Done says what the worker did with its Command, a.ID.
func (c Client) Done(ctx context.Context, a spec.EngineApplied) error {
	a.Contract = spec.DoorVersion
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return c.told(ctx, spec.EngineAppliedPath, body)
}

// told posts body, a worker's word of its Command, to path.
func (c Client) told(ctx context.Context, path string, body []byte) error {
	var q spec.EngineQueued
	if _, err := c.exchange(ctx, http.MethodPost, path, body, 0, map[int]any{http.StatusOK: &q}); err != nil {
		return err
	}
	return contract(q.Contract)
}
