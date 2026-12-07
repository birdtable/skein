package spec

import (
	"fmt"
	"sync"
)

// RunRecords keeps a record of each run that changes something. A run that
// changes nothing begins none.
type RunRecords interface {
	// Begin opens the record of the run argv makes: no record and the error
	// where it cannot be kept.
	Begin(argv []string) (RunRecord, error)
	// Where names the place the records go, for what is said of one that
	// was not written.
	Where() string
}

// A RunRecord is one run's record. A write that fails does not stop the
// run: Finish gives the first.
type RunRecord interface {
	Change(line string)
	Set(field string, v any)
	Finish(code int, outcome, summary string) error
}

var (
	runRecordsMu sync.Mutex                             //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
	runRecords   func(state string) (RunRecords, error) //nolint:gochecknoglobals // the build's one wiring seam, as WiredProcesses's; cmd/skein's init fills it
)

// RegisterRunRecords wires at as the build's run records under a state
// folder, and returns a function that puts back what was wired before, for
// a test's cleanup.
func RegisterRunRecords(at func(state string) (RunRecords, error)) (restore func()) {
	runRecordsMu.Lock()
	defer runRecordsMu.Unlock()
	prev := runRecords
	runRecords = at
	return func() {
		runRecordsMu.Lock()
		defer runRecordsMu.Unlock()
		runRecords = prev
	}
}

// WiredRunRecords is the run records under the state folder state that the
// build wired, or ErrNotRegistered naming them.
func WiredRunRecords(state string) (RunRecords, error) {
	runRecordsMu.Lock()
	at := runRecords
	runRecordsMu.Unlock()
	if at == nil {
		return nil, fmt.Errorf("the run records: %w", ErrNotRegistered)
	}
	return at(state)
}
