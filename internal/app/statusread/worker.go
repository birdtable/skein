package statusread

import (
	"errors"
	"io/fs"

	"github.com/birdtable/skein/internal/app/capture"
	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Worker is what status says of a fleet's Engine worker: when it last
// finished a round, UTC, "" when none has, and how far the fleet's history
// is taken into its record as its last pass kept it, nil where none was.
type Worker struct {
	LastRound string            `json:"lastRound,omitempty"`
	Intake    *capture.Progress `json:"intake,omitempty"`
	// Reading is the Engine's reading status answered from, where it took one.
	Reading *ReadingAge `json:"reading,omitempty"`
}

// WorkerOf is fleet's Worker under d, with unread and why a part of it
// could not be read. An intake no pass kept is none, and one kept that
// does not read is unread, never none (R5).
func WorkerOf(d paths.Dirs, fleet string, unread []string) (Worker, []string) {
	var w Worker
	w.LastRound, unread = LastRound(d, fleet, unread)
	var p capture.Progress
	switch err := derived.Read(d, fleet, capture.ProgressName, &p); {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, derived.ErrNoCache):
	case err != nil:
		unread = append(unread, "the intake's progress: "+err.Error())
	default:
		w.Intake = &p
	}
	return w, unread
}
