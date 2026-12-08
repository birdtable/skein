package hooks

import (
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HoldUnsent keeps e under state as an event with no row yet, until the
// returned sent is called (facts/unsent).
func HoldUnsent(state string, e spec.SpoolEvent) (sent func(), err error) {
	return unsent.Hold(state, e)
}
