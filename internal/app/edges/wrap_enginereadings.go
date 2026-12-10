package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineReadings returns a spec.EngineReadings that calls readings
// through r, one edge event per call, its target the fleet it names, and l,
// the engine door's row, registered in Linked; it is an error only where
// Register refuses l. It holds no state of its own and changes no argument
// and no result, so what a reading left unread, stale or none stays so
// (7.7 rule 10, R5).
func WrapEngineReadings(readings spec.EngineReadings, r *Recorder, l Link) (spec.EngineReadings, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineReadingsEdge{readings: readings, r: r, adapter: l.Adapter}, nil
}

type engineReadingsEdge struct {
	readings spec.EngineReadings
	r        *Recorder
	adapter  string
}

// PutReading is spec.EngineReadings' PutReading, recorded.
func (w engineReadingsEdge) PutReading(ctx context.Context, m spec.EngineReadingPut) error {
	return w.r.CallContext(ctx, w.adapter, "reading-put", m.Project, func() (Sent, error) {
		return Sent{}, w.readings.PutReading(ctx, m)
	})
}

// Reading is spec.EngineReadings' Reading, recorded.
func (w engineReadingsEdge) Reading(ctx context.Context, project string) (spec.EngineReading, error) {
	return recorded(ctx, w.r, w.adapter, "reading", project, func() (spec.EngineReading, error) {
		return w.readings.Reading(ctx, project)
	})
}
