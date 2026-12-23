package hooks

import (
	"time"

	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// KeepUnsent keeps e, filled, under d's state folder as an event with no
// row, for skein-engine to take in (facts/unsent). It is what a hook writes
// when a row's send fails or is skipped, and only then. An event of no
// project has no rows, and is not kept.
func KeepUnsent(d paths.Dirs, e spec.SpoolEvent) error {
	_, err := unsent.Hold(d.State, unsent.Filled(e))
	return err
}

// KeepTurnEnd is KeepUnsent for the end of a turn whose ask got no answer:
// one file a session, written over (facts/unsent).
func KeepTurnEnd(d paths.Dirs, e spec.SpoolEvent) error {
	return unsent.HoldTurnEnd(d.State, unsent.Filled(e))
}

// Filled is e with v, id, ts and machine set where unset, its data whole
// (facts/unsent).
func Filled(e spec.SpoolEvent) spec.SpoolEvent { return unsent.Filled(e) }

// Content is e as its row is put and the content it brings: data too large
// for the row goes as content, named by its digest (facts/unsent).
func Content(e spec.SpoolEvent) (spec.SpoolEvent, []byte, error) { return unsent.Content(e) }

// NewID is a new event id for t (facts/unsent).
func NewID(t time.Time) string { return unsent.NewID(t) }
