package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Reading is project's reading as the Engine holds it: None where it has
// none, and a socket that does not answer an error, which a caller reads as
// "the Engine is down, read live", never as a fleet with nothing in it.
func (c Client) Reading(ctx context.Context, project string) (spec.EngineReading, error) {
	body, err := json.Marshal(spec.EngineLaunchAsk{Contract: spec.DoorVersion, Project: project})
	if err != nil {
		return spec.EngineReading{}, err
	}
	var got spec.EngineReading
	if err := c.call(ctx, http.MethodPost, spec.EngineReadingReadPath, body, &got); err != nil {
		return spec.EngineReading{}, err
	}
	return got, contract(got.Contract)
}

// PutReading hands the Engine a reading, a build begun or a build failed, as
// the fleet's worker sends it after each round.
func (c Client) PutReading(ctx context.Context, m spec.EngineReadingPut) error {
	m.Contract = spec.DoorVersion
	return c.write(ctx, spec.EngineReadingPutPath, m)
}
