package tui

import (
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// pageDown is pageWorld with the Engine stopped at 11:45 under ten open agents.
func pageDown() World {
	w := pageWorld()
	w.Engine, w.EngineDownAt = EngineDown, time.Date(2026, 12, 10, 11, 45, 0, 0, time.Local)
	w.EngineEnded = "A command stopped it at 11:45."
	for i, n := range []int{6, 4} {
		w.Fleets[i].Running, w.Fleets[i].Off = n, w.Fleets[i].Off-n
	}
	return w
}

// Fleets with the Engine down, and once it is back, are the page's 3.4 and 3.5.
//
// What it costs when this fails: a person whose agents are all refused reads
// something else than what stopped, when, and the one row that ends it.
func TestTheEngineDownAndBackAreThePages(t *testing.T) {
	t.Parallel()
	m := New(pageLook()).Making(newFleetOf(t)).Showing(pageDown())
	m.ctx = t.Context()
	m.Acting(&recordingHand{})
	got := pageDraws(m)
	pageframe.Same(t, "3.4", got)
	uitest.Golden(t, "frame-3.4-80", got)

	m.startedEngine(engineMsg{did: Did{OK: true, Says: "the Engine is up: 3 fleets resumed"}, at: time.Date(2026, 12, 10, 12, 11, 0, 0, time.Local), took: 800 * time.Millisecond})
	back := pageDown()
	back.Engine, back.EngineEnded, back.EngineDownAt = EngineUp, "", time.Time{}
	got = pageDraws(m.Showing(back))
	pageframe.Same(t, "3.5", got)
	uitest.Golden(t, "frame-3.5-80", got)
}
