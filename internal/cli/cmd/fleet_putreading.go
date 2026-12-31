package cmd

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/readings"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ReadingRows is the Engine's keeping of a fleet's reading, as the worker
// uses it.
type ReadingRows = spec.EngineReadings

// EngineReadings is the client of the fleet readings skein-engine keeps, in
// a state folder; nil where nothing is wired, which keeps none.
var EngineReadings func(state string) ReadingRows //nolint:gochecknoglobals // the binary's wiring, as EngineNotices

// readingPutWithin bounds a put: a round never waits on the Engine for it.
const readingPutWithin = 5 * time.Second

// putReading hands the Engine whose state folder is state m, for project. A
// put the Engine does not answer leaves the reading it holds as it was, which
// a read dates.
func putReading(ctx context.Context, state, project string, m spec.EngineReadingPut) {
	if EngineReadings == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readingPutWithin)
	defer cancel()
	m.Project = project
	_ = EngineReadings(state).PutReading(ctx, m) //nolint:errcheck // an Engine that does not answer keeps the older reading, which a read dates
}

// readAndPut is fl.read, which a watch's round also hands the Engine: the
// reading begun before it, and after it the report and world it kept, or why
// there is none (a world not read whole, loop.Crew.Snapshot). Other commands
// read as they did.
func (fl *crew) readAndPut(ctx context.Context) {
	if !fl.Watching {
		fl.read(ctx)
		return
	}
	project, from := fl.Roster.Project, time.Now()
	putReading(ctx, fl.Dirs.State, project, readings.Building(project))
	fl.read(ctx)
	defer fl.showRound(ctx, from)
	at := fl.Now()
	world, ok := fl.Snapshot(at, fl.Mark)
	if !ok {
		putReading(ctx, fl.Dirs.State, project, readings.Failed(project, "the round's world was not read whole: "+fl.NotWhole(fl.Mark)))
		return
	}
	fl.turns.whole(ctx, readings.Whole(project, at, fl.report, world), from, fl.readNow)
}
