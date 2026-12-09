package read

import (
	"context"
	"errors"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A heldStore is the view's spec.TranscriptStore: it reads where a fleet's
// record stopped on a file and goes on from there, and writes nothing. Its
// Note keeps nothing and its Refused is never true, since the Engine's
// worker is the one that feeds the record.
type heldStore struct {
	rows    spec.FactHolder
	fleets  func() []string
	machine string
	read    spec.FactRead
}

// Resume is where a fleet's record stopped reading the file, the parser's
// state there and what its rows hold before it, false when no fleet holds
// state to go on from, or the Engine is down. A read that fails is its
// error, never nothing held.
func (s *heldStore) Resume(ctx context.Context, id transcriptfact.FileID) (transcriptfact.Held, bool, error) {
	if id.Machine == "" {
		id.Machine = s.machine
	}
	for _, fleet := range s.fleets() {
		held, ok, err := s.rows.FactsHeld(ctx, fleet, id, s.read)
		switch {
		case errors.Is(err, spec.ErrEngineNotOwned), errors.Is(err, spec.ErrNoFacts):
			continue // a fleet the engine does not keep, or keeps no facts of, holds no file
		case errors.Is(err, spec.ErrEngineDown):
			return transcriptfact.Held{}, false, nil // nothing is held while it is down: the file is read from its start
		case err != nil:
			return transcriptfact.Held{}, false, err
		}
		if ok {
			return held, true, nil
		}
	}
	return transcriptfact.Held{}, false, nil
}

// Note keeps nothing: the view does not write the record.
func (*heldStore) Note(transcriptfact.FileID, string, int64, int64, []byte, transcriptfact.Facts) {}

// Refused is false: no note of the view's was written to refuse.
func (*heldStore) Refused(transcriptfact.FileID) bool { return false }
