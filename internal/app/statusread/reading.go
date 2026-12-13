package statusread

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// FleetReadings is the Engine's kept reading of a fleet (spec.EngineReading),
// one call; an error is an Engine that does not answer.
type FleetReadings interface {
	Reading(ctx context.Context, project string) (spec.EngineReading, error)
}

// A Kept is what a command takes from the Engine's reading of a fleet:
// the reading where it is whole and young, and the line it says first.
type Kept struct {
	// Reading is the Engine's, handed on as it came: its Report and World
	// are read by the command that asked.
	Reading spec.EngineReading
	// Line is what the command says first: how old the reading is, or why
	// it reads live.
	Line string
	// Live is true where the command reads the fleet itself: no Engine, no
	// reading yet, or one too old (R5: a reading that is not whole is never
	// handed on as if it were).
	Live bool
}

// KeptOf is project's reading from r at now: young and whole, it is taken
// and its age said; stale, it is said so, with why its last build failed,
// and read live, and young but built before the fleet's last command, read
// live saying so; none or no Engine, read live, the stale line the only one a
// person is told.
func KeptOf(ctx context.Context, r FleetReadings, project string, now time.Time) Kept {
	got, err := r.Reading(ctx, project)
	switch {
	case err != nil || got.None || len(got.Report) == 0:
		return Kept{Live: true}
	case got.Stale && now.Sub(got.At) <= spec.ReadingStaleAfter:
		return Kept{Live: true, Line: "the Engine's reading is from before the fleet's last command: read live"}
	case got.Stale || now.Sub(got.At) > spec.ReadingStaleAfter:
		line := "the Engine's reading is " + age(now, got.At) + " old, past " + spec.ReadingStaleAfter.String() + ": read live"
		if got.Failed != "" {
			line += "; its last build failed: " + got.Failed
		}
		return Kept{Live: true, Line: line}
	}
	line := "the fleet, as the Engine read it " + age(now, got.At) + " ago"
	if got.Rebuilding {
		line += ", a newer one building"
	}
	if got.Failed != "" {
		line += "; its last build failed: " + got.Failed
	}
	return Kept{Reading: got, Line: line}
}

// ReadingAge is the Engine's reading a report was taken from: when it was
// built, whether a newer one is building, and why the last build failed.
type ReadingAge struct {
	At         time.Time `json:"at"`
	Rebuilding bool      `json:"rebuilding,omitempty"`
	Failed     string    `json:"failed,omitempty"`
}

// age is how long before now at was, to a tenth of a second.
func age(now, at time.Time) string {
	return now.Sub(at).Round(100 * time.Millisecond).String()
}
