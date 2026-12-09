package read

import (
	"context"
	"errors"
	"sync"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A FactsStore is the view's transcript store, and it only reads. Resume is
// where a fleet's record stopped reading a file: the record the fleet's
// worker feeds each round, its one feeder. The view puts no note, flushes
// nothing and sweeps nothing. Its cache holds each parser in memory, so a
// file is parsed from the record's checkpoint on, and then only as it
// grows; a file the record holds nothing of is parsed from its start.
type FactsStore struct {
	rows    spec.FactHolds
	fleets  func() []string
	machine string
	read    spec.FactRead
	mu      sync.Mutex
	fleet   map[fileKey]string // the fleet each file was found held in
}

type fileKey struct {
	machine  string
	dev, ino uint64
}

var _ spec.TranscriptStore = (*FactsStore)(nil)

// NewFactsStore is the view's store over rows: the fleets a file's record
// may be in, the machine a file read with none of its own is on, and how
// the parser goes on from a checkpoint, as the worker's feeder writes it.
func NewFactsStore(rows spec.FactHolds, fleets func() []string, machine string, read spec.FactRead) *FactsStore {
	return &FactsStore{rows: rows, fleets: fleets, machine: machine, read: read, fleet: map[fileKey]string{}}
}

// Resume is where a fleet's record stopped reading the file, the parser's
// state there and what its rows hold before it, false when no fleet holds
// state to go on from. A read that fails is its error, never nothing held;
// with skein-engine down nothing is held, and the file is read from its
// start.
func (s *FactsStore) Resume(ctx context.Context, id transcriptfact.FileID) (transcriptfact.Held, bool, error) {
	if id.Machine == "" {
		id.Machine = s.machine
	}
	k := fileKey{id.Machine, id.Dev, id.Ino}
	s.mu.Lock()
	known := s.fleet[k]
	s.mu.Unlock()
	fleets := s.fleets()
	if known != "" {
		fleets = []string{known}
	}
	for _, fleet := range fleets {
		held, ok, err := s.rows.FactsHeld(ctx, fleet, id, s.read)
		switch {
		case errors.Is(err, spec.ErrEngineNotOwned), errors.Is(err, spec.ErrNoFacts):
			continue // a fleet the engine does not keep, or keeps no facts of, holds no file
		case errors.Is(err, spec.ErrEngineDown):
			return transcriptfact.Held{}, false, nil
		case err != nil:
			return transcriptfact.Held{}, false, err
		case ok:
			s.mu.Lock()
			s.fleet[k] = fleet
			s.mu.Unlock()
			return held, true, nil
		}
	}
	return transcriptfact.Held{}, false, nil
}

// Note keeps nothing: what the view parsed past the record stays in its
// cache, and the worker writes the record.
func (*FactsStore) Note(transcriptfact.FileID, string, int64, int64, []byte, transcriptfact.Facts) {}

// Refused is false: the view puts no note, so none is refused.
func (*FactsStore) Refused(transcriptfact.FileID) bool { return false }
