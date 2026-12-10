// Package readings makes the puts a fleet's worker hands the Engine, which
// keeps each fleet's last reading (spec.EngineReadingPut).
package readings

import (
	"encoding/json"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Whole is the put of one reading, report and world encoded as they were
// read at at. A reading that does not encode is a Failed put saying so, never
// a half of one.
func Whole(project string, at time.Time, report, world any) spec.EngineReadingPut {
	r, err := json.Marshal(report)
	if err != nil {
		return Failed(project, "the report did not encode: "+err.Error())
	}
	w, err := json.Marshal(world)
	if err != nil {
		return Failed(project, "the world did not encode: "+err.Error())
	}
	return spec.EngineReadingPut{Project: project, At: at.UTC(), Report: r, World: w}
}

// Failed is the put of a round that made no reading, and why.
func Failed(project, why string) spec.EngineReadingPut {
	return spec.EngineReadingPut{Project: project, Failed: why}
}

// Building is the put of a round that has begun.
func Building(project string) spec.EngineReadingPut {
	return spec.EngineReadingPut{Project: project, Building: true}
}
