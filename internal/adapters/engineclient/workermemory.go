package engineclient

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TellWorkerMemory tells the Engine a worker's own Go memory, which no other
// process can read of it; the Engine puts it in its run's answer beside the
// process's footprint.
func (c Client) TellWorkerMemory(ctx context.Context, m spec.EngineWorkerMemory) error {
	m.Contract = spec.DoorVersion
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var up spec.EngineUp
	if err := c.call(ctx, http.MethodPost, spec.EngineWorkerMemoryPath, body, &up); err != nil {
		return err
	}
	return contract(up.Contract)
}

// WorkerMemoryTeller is TellWorkerMemory of the Engine whose state folder is
// state.
func WorkerMemoryTeller(state string) func(context.Context, spec.EngineWorkerMemory) error {
	return AtSocket(state).TellWorkerMemory
}
