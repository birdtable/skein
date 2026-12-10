package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineLogs returns a spec.EngineLogs that calls logs through r, one
// edge event per request, and l, the engine door's row, registered in
// Linked; it is an error only where Register refuses l. It holds no state of
// its own and changes no argument and no result (7.7 rule 10).
func WrapEngineLogs(logs spec.EngineLogs, r *Recorder, l Link) (spec.EngineLogs, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineLogsEdge{logs: logs, r: r, adapter: l.Adapter}, nil
}

type engineLogsEdge struct {
	logs    spec.EngineLogs
	r       *Recorder
	adapter string
}

// Log is spec.EngineLogs' Log, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineLogsEdge) Log(ctx context.Context) (spec.EngineLog, error) {
	var out spec.EngineLog
	err := w.r.CallContext(ctx, w.adapter, "log", "", func() (Sent, error) {
		var err error
		out, err = w.logs.Log(ctx)
		return Sent{}, err
	})
	return out, err
}
