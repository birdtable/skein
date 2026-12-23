package cmd

import (
	"sync/atomic"

	look "github.com/birdtable/go-console/ui"
)

// bannered is the session a banner was drawn on: its running line would give
// the version a second time.
var bannered atomic.Pointer[look.Session] //nolint:gochecknoglobals // beside con, the run's one session

// Arrive draws the banner once a run, where the session paints and is wide
// enough, and says whether one is on the screen. Never for a screen reader
// (ACCESSIBLE, --accessible): it would read the braille and the block letters
// a cell at a time, and go-console draws its banner there (G-129), so the
// caller prints its plain heading instead. Never where the terminal has no
// Unicode either: the block letters in ASCII read as noise.
func Arrive(version string) bool {
	if con.Accessible() || !con.Terminal().Unicode || !con.Arrive(Brand(), version) {
		return false
	}
	bannered.Store(con)
	return true
}
