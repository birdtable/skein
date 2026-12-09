package factfake

import (
	"context"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Feeder is a fleet's one feeder in a test, spec.TranscriptStore over
// Rows: each note a transcript cache makes is put in Fleet's record at
// once, on Machine, in Read's format. It stands in for the fleet's worker,
// so a reader's test can seed the record the way the worker would.
type Feeder struct {
	Rows    *FactRows
	Fleet   string
	Machine string
	Read    spec.FactRead
}

var _ spec.TranscriptStore = Feeder{}

// Resume is where Fleet's record stopped reading the file.
func (f Feeder) Resume(ctx context.Context, id transcriptfact.FileID) (transcriptfact.Held, bool, error) {
	id.Machine = f.Machine
	return f.Rows.FactsHeld(ctx, f.Fleet, id, f.Read)
}

// Note puts what the cache read of the file in Fleet's record.
func (f Feeder) Note(id transcriptfact.FileID, path string, from, to int64, state []byte, facts transcriptfact.Facts) {
	id.Machine = f.Machine
	_, _ = f.Rows.PutFacts(context.Background(), f.Fleet, []spec.FactNote{{ID: id, Path: path, From: from, To: to, State: state, Format: f.Read.Format, Facts: facts}}, nil) //nolint:forbidigo,errcheck // spec.TranscriptStore's Note carries no context and returns nothing; a failed put leaves the record as it was
}

// Refused is false: the fake's puts are taken whole or found written.
func (Feeder) Refused(transcriptfact.FileID) bool { return false }

// PutCount is how many puts Fleet's record has taken.
func (f Feeder) PutCount() int {
	f.Rows.mu.Lock()
	defer f.Rows.mu.Unlock()
	return f.Rows.Puts[f.Fleet]
}
