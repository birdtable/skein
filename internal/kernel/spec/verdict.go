package spec

import (
	"fmt"
	"sync"
	"time"
)

// The verdicts an E2E line gives.
const (
	VerdictProven  = "proven"
	VerdictFailed  = "failed"
	VerdictWaiting = "waiting"
)

// A Verdict is one E2E line read. facts/runlog parses it from the run logs and the messages;
// a reader outside the facts layer, the morning report, takes it from here, so it never
// imports the parser: cmd/skein wires the parser in (RegisterVerdicts).
type Verdict struct {
	Agent   string    `json:"agent"`
	Verdict string    `json:"verdict"`
	Subject string    `json:"subject"`
	SHA     string    `json:"sha,omitempty"`
	Note    string    `json:"note,omitempty"`
	At      time.Time `json:"at,omitzero"` // a message's time; zero for a run log line
	Where   string    `json:"where"`       // file:line, or the transcript
}

// VerdictReader reads the verdicts in text, from where: each verdict, and the words for the
// lines that open as a verdict and do not read as one, "" for none.
type VerdictReader func(text, where string) (vs []Verdict, rejected string)

//nolint:gochecknoglobals // the build's one wiring of the parser, as RegisterTranscripts's
var (
	verdictsMu sync.Mutex
	verdicts   VerdictReader
)

// RegisterVerdicts wires r as the build's verdict reader and returns a function that puts
// back what was wired before, for a test's cleanup. A build wires once.
func RegisterVerdicts(r VerdictReader) (restore func()) {
	verdictsMu.Lock()
	defer verdictsMu.Unlock()
	prev := verdicts
	verdicts = r
	return func() {
		verdictsMu.Lock()
		defer verdictsMu.Unlock()
		verdicts = prev
	}
}

// WiredVerdicts is the reader the build wired, or ErrNotRegistered naming it.
func WiredVerdicts() (VerdictReader, error) {
	verdictsMu.Lock()
	defer verdictsMu.Unlock()
	if verdicts == nil {
		return nil, fmt.Errorf("the E2E verdict reader: %w", ErrNotRegistered)
	}
	return verdicts, nil
}
