package statusread

import (
	"errors"
	"io/fs"

	"github.com/birdtable/skein/internal/app/beside"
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
	// Background is the last run of each piece of slow work the worker runs
	// beside its rounds (the Engine's prune), running or ended, as it kept
	// them.
	Background []beside.Piece `json:"background,omitempty"`
	// Cost is what the worker spent on its last rounds, as it told the
	// Engine; nil where the Engine holds none of its rounds.
	Cost *Cost `json:"cost,omitempty"`
	// Failing is the worker's last rounds failing in a row, nil where its
	// last round ran or none is held.
	Failing *Failing `json:"failing,omitempty"`
}

// CostLine is the worker's cost as status says it, none where it is unknown.
func (w Worker) CostLine() []string {
	if w.Cost == nil {
		return nil
	}
	return []string{"worker " + w.Cost.Said()}
}

// Running is the line of each piece of background work that runs now.
func (w Worker) Running() []string {
	var out []string
	for _, p := range w.Background {
		if p.Running() {
			out = append(out, beside.Said(p))
		}
	}
	return out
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
	bg, err := beside.Kept(d, fleet)
	if err != nil {
		unread = append(unread, "the background work's record: "+err.Error())
	}
	w.Background = bg
	return w, unread
}
