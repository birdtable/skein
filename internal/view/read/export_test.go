package read

import "github.com/birdtable/skein/internal/kernel/spec"

// Parsed is how many transcript bytes r has parsed: the reader's work,
// counted, for the tests that hold it.
func (r *Reader) Parsed() int64 { return r.tx.Parsed() }

// NewHeldStore is the view's store over rows, for the tests.
func NewHeldStore(rows spec.FactHolder, fleets []string, machine string, read spec.FactRead) spec.TranscriptStore {
	return &heldStore{rows: rows, fleets: func() []string { return fleets }, machine: machine, read: read}
}
