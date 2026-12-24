package cmd

import (
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// Going into a session is said in the agreed page's words: under Superset where
// its window shows it, under tmux the keys that come back, and that skein stays
// open. The frame holds both launchers' lines, one after the other.
//
// What it costs when this fails: a person is taken to another window or session
// and does not know where to look, or how to come back.
func TestGoingIntoASessionIsSaidAsThePageHasIt(t *testing.T) {
	t.Parallel()
	superset, _ := takenIn("superset", "hub", "workspace acme-hub, tab hub", "", true)
	tmux, stays := takenIn("tmux", "hub", "", "ctrl+b, then d", true)
	frame := superset + "\n\n" + tmux + "\n" + stays
	uitest.Golden(t, "frame-1.5-80", frame)
	pageframe.Same(t, "1.5", frame)
}
