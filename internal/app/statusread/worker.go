package statusread

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/capture"
	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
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
	// Held is the fleet's worker held by the Engine after too many ends, nil
	// where it is not.
	Held *Held `json:"held,omitempty"`
}

// Held is a fleet's worker the Engine runs no more: since when, and how many
// times it had ended.
type Held struct {
	Since time.Time `json:"since"`
	Ends  int       `json:"ends"`
	// Acting is one that starts again by itself, once a write or a launch its
	// last loop began has ended (spec.Keeping.Acting).
	Acting bool `json:"acting,omitempty"`
}

// HeldWords says k, a held fleet's keeping state: "the Engine stopped keeping
// acme after it ended 5 times, at 2026-12-15T14:02:00Z", or why it waits where
// it starts again by itself.
func HeldWords(k spec.Keeping) string {
	if k.Acting {
		return fmt.Sprintf("the Engine stopped keeping %s at %s, until something its last loop began has ended", k.Fleet, clock.Stamp(k.Since))
	}
	return fmt.Sprintf("the Engine stopped keeping %s after it ended %d times, at %s", k.Fleet, k.Ends, clock.Stamp(k.Since))
}

// HeldLine is fleet's worker held as status says it, with again, the line that
// starts it; none where it is not held.
func (w Worker) HeldLine(fleet, again string) []string {
	if w.Held == nil {
		return nil
	}
	if w.Held.Acting {
		return []string{HeldWords(spec.Keeping{Fleet: fleet, Since: w.Held.Since, Acting: true}) + ", so no round runs: it starts again by itself then"}
	}
	return []string{HeldWords(spec.Keeping{Fleet: fleet, Since: w.Held.Since, Ends: w.Held.Ends}) + ", so no round runs: " + again + " starts it again; the Engine's log says why it ended"}
}

// CostLine is the worker's cost as status says it, none where it is unknown.
func (w Worker) CostLine() []string {
	if w.Cost == nil {
		return nil
	}
	return []string{"loop " + w.Cost.Said()}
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
