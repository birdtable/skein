package statusread

import (
	"context"
	"encoding/json"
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
	// World is the worker's world as the reading kept it, young or stale:
	// what a command takes its index of the ledger from (loop.SeedIndex),
	// which finds its place again or reads the ledger whole.
	World json.RawMessage
}

// keptOldest is the oldest reading KeptOf takes. A loaded machine's round
// runs past spec.ReadingStaleAfter, and a live read there takes longer still;
// a reading older than this is one no round is replacing.
const keptOldest = 2 * time.Minute

// KeptOf is project's reading from r at now, for status, which only reads:
// whole and no older than keptOldest, it is taken and its age said, over a
// round where it is past spec.ReadingStaleAfter; older, it is said so, with
// why its last build failed, and read live; none or no Engine, read live,
// that line the only one a person is told.
func KeptOf(ctx context.Context, r FleetReadings, project string, now time.Time) Kept {
	got, err := r.Reading(ctx, project)
	switch {
	case err != nil || got.None || len(got.Report) == 0:
		return Kept{Live: true}
	case now.Sub(got.At) > keptOldest:
		line := "the Engine's reading is " + age(now, got.At) + " old, past " + keptOldest.String() + ": read live"
		if got.Failed != "" {
			line += "; its last build failed: " + got.Failed
		}
		return Kept{Live: true, Line: line, World: got.World}
	}
	line := "the fleet, as the Engine read it " + age(now, got.At) + " ago"
	if got.Stale || now.Sub(got.At) > spec.ReadingStaleAfter {
		line += ", over a round (" + spec.ReadingStaleAfter.String() + ")"
	}
	if got.Rebuilding {
		line += ", a newer one building"
	}
	if got.Failed != "" {
		line += "; its last build failed: " + got.Failed
	}
	return Kept{Reading: got, Line: line, World: got.World}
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
