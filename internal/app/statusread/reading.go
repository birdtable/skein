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
	// reading yet, one from before a Command changed the fleet, one no round
	// could replace, or one too old (R5: a reading that is not whole is never
	// handed on as if it were, nor an old state where the last read failed).
	Live bool
	// Older is true where Live is and Reading may still answer, its age said
	// (OlderLine), if the live read does not end in time.
	Older bool
	// World is the worker's world as the reading kept it, young or stale:
	// what a command takes its index of the ledger from (loop.SeedIndex),
	// which finds its place again or reads the ledger whole.
	World json.RawMessage
}

// keptOldest is the oldest reading that answers in place of a live read cut
// off: a loaded machine's round runs past spec.ReadingStaleAfter, and a
// reading older than this is one no round is replacing.
const keptOldest = 2 * time.Minute

// KeptOf is project's reading from r at now, for status, which only reads:
// young and whole, it is taken and its age said; past
// spec.ReadingStaleAfter, it is said so and read live, the reading handed on as
// Older up to keptOldest. One whose next build failed is read live, saying why,
// and never answers in its place: what that build could not read is unread, not
// as it was. A young one a Command outdated is read live and nothing is said of
// it, as with none or no Engine; an old one says its age.
func KeptOf(ctx context.Context, r FleetReadings, project string, now time.Time) Kept {
	got, err := r.Reading(ctx, project)
	switch {
	case err != nil || got.None:
		return Kept{Live: true}
	case len(got.Report) == 0 && now.Sub(got.At) <= spec.ReadingStaleAfter:
		return Kept{Live: true, World: got.World}
	case got.Failed != "":
		return Kept{Live: true, Line: "the Engine's reading is " + age(now, got.At) + " old, and its last build failed: " + got.Failed + ": read live", World: got.World}
	case got.Stale || now.Sub(got.At) > spec.ReadingStaleAfter:
		k := Kept{Live: true, Line: "the Engine's reading is " + age(now, got.At) + " old, past " + spec.ReadingStaleAfter.String() + ": read live", World: got.World}
		if len(got.Report) > 0 && now.Sub(got.At) <= keptOldest {
			k.Reading, k.Older = got, true
		}
		return k
	}
	return Kept{Reading: got, Line: readAgo(got, now), World: got.World}
}

// OlderLine is what a command says first at now where Older's reading answers
// for a live read that had not ended within after.
func (k Kept) OlderLine(now time.Time, after time.Duration) string {
	return readAgo(k.Reading, now) + "; a live read did not end within " + after.String()
}

// readAgo is got's age at now, and whether a newer one is building.
func readAgo(got spec.EngineReading, now time.Time) string {
	line := "the fleet, as the Engine read it " + age(now, got.At) + " ago"
	if got.Rebuilding {
		line += ", a newer one building"
	}
	return line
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
