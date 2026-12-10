package cmd

import (
	"context"
	"encoding/json"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineReadings is the client of the fleet readings skein-engine keeps, in
// a state folder; nil where nothing is wired, which keeps none.
var EngineReadings func(state string) spec.ReadingRows //nolint:gochecknoglobals // the binary's wiring, as EngineNotices

// readingPutWithin bounds a put: a round never waits on the Engine for it.
const readingPutWithin = 5 * time.Second

// putReading hands the Engine fl's reading: building when a round begins, the
// whole reading it made when it ends, or why it made none. A put that fails
// leaves the reading the Engine holds as it was, which says how old it is.
func putReading(ctx context.Context, fl *crew, m spec.EngineReadingPut) {
	if EngineReadings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	m.Project = fl.Roster.Project
	_ = EngineReadings(fl.Dirs.State).PutReading(ctx, m) //nolint:errcheck // an Engine that does not answer keeps the older reading, which a read dates
}

// putWholeReading is the round's report and world, put as one reading.
func putWholeReading(ctx context.Context, fl *crew, at time.Time) {
	report, err := json.Marshal(fl.report)
	if err != nil {
		putReading(ctx, fl, spec.EngineReadingPut{Failed: "the report did not encode: " + err.Error()})
		return
	}
	world, err := json.Marshal(fl.World)
	if err != nil {
		putReading(ctx, fl, spec.EngineReadingPut{Failed: "the world did not encode: " + err.Error()})
		return
	}
	putReading(ctx, fl, spec.EngineReadingPut{At: at.UTC(), Report: report, World: world})
}
