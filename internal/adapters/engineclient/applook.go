package engineclient

// When a person last looked at a fleet in the app, asked of the socket:
// spec.AppLooks, each call one request.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutAppLook is spec.AppLooks's.
func (c Client) PutAppLook(ctx context.Context, project string, at time.Time) error {
	return c.write(ctx, spec.EngineAppLookPath, spec.EngineAppLook{Contract: spec.DoorVersion, Project: project, At: at})
}

// AppLooked is spec.AppLooks's.
func (c Client) AppLooked(ctx context.Context, project string) (time.Time, error) {
	var got spec.EngineAppLooked
	err := c.ask(ctx, spec.EngineAppLookedPath, spec.EngineAppLookAsk{Contract: spec.DoorVersion, Project: project}, &got)
	if err == nil {
		err = contract(got.Contract)
	}
	if err != nil || got.At == nil {
		return time.Time{}, err
	}
	return *got.At, nil
}
