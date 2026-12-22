package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// payloadWait is how long past Timeout a call that carries a payload may
// take, to send its bytes and have them committed.
const payloadWait = 30 * time.Second

var (
	_ spec.EngineEvents  = Client{}
	_ spec.MachineEvents = Client{}
)

// PutEvent sends e, and the payload it names, to the fleet e.Project, and
// returns once the engine has committed it: spec.ErrEngineNotOwned when it
// does not own the fleet, spec.ErrRefusedRow where the record refuses the
// event. A caller with less time than Timeout gives ctx its own deadline.
func (c Client) PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	body, err := json.Marshal(spec.EngineEvent{Contract: spec.DoorVersion, Event: e, Payload: payload})
	if err != nil {
		return err
	}
	var wait time.Duration
	if len(payload) > 0 {
		wait = payloadWait
	}
	var done spec.EngineDone
	if err := step.Act(ctx, func(ctx context.Context) error {
		_, err := c.exchange(ctx, http.MethodPost, spec.EngineEventPath, body, wait, map[int]any{http.StatusOK: &done})
		return err
	}); err != nil {
		return err
	}
	return contract(done.Contract)
}

// PutMachineEvents sends events, which no fleet holds, to the machine's
// database, and returns once the engine has committed them.
func (c Client) PutMachineEvents(ctx context.Context, events []spec.SpoolEvent) error {
	body, err := json.Marshal(spec.EngineMachineEvents{Contract: spec.DoorVersion, Events: events})
	if err != nil {
		return err
	}
	var done spec.EngineDone
	c.timeout = max(c.timeout, OwnTimeout) // the machine's database may be opening, as a fleet's is
	if err := step.Act(ctx, func(ctx context.Context) error {
		_, err := c.exchange(ctx, http.MethodPost, spec.EngineMachineEventsPath, body, 0, map[int]any{http.StatusOK: &done})
		return err
	}); err != nil {
		return err
	}
	return contract(done.Contract)
}
