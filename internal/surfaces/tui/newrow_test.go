package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// Fleets ends on a row that makes a new fleet and one that adds a fleet that is
// there, which ↵ opens; where there is no fleet they are its only rows, the
// first selected. An app that makes none has no row, and
// neither has one that could not read which fleets there are.
//
// What it costs when this fails: a person with no fleet meets a list of nothing
// and has to know the key, or ↵ on the row opens This computer.
func TestFleetsEndsOnTheNewFleetRow(t *testing.T) {
	t.Parallel()
	model := func(w World) *Model { return New(widgets.Look{Plain: true}).Showing(w) }
	m := model(fourFleets()).Making(&fakeMaker{dir: "/src/shop"})
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "down", "down", "down", "down").Frame
	uitest.Golden(t, "fleets-new-80", f)
	has(t, f, "▌› + New fleet …", "$ skein fleet")
	if uitest.Run(s, 80, 24, "enter"); m.Screen() != ScreenNewFleet {
		t.Errorf("↵ on it opens %v:\n%s", m.Screen(), m.View())
	}
	none := uitest.Run(uitest.ModelScreen(model(World{Counted: true}).Making(&fakeMaker{dir: "/src/shop"})), 80, 24).Frame
	has(t, none, "No fleets on this computer yet.", "▌› New fleet …", "Add a fleet …               one that already has a skein.toml", "↵  open")
	for name, m := range map[string]*Model{
		"an app that makes none": model(fourFleets()),
		"fleets unread":          model(World{Counted: true, Unread: "the disk said no"}).Making(&fakeMaker{dir: "/src/shop"}),
	} {
		if f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; strings.Contains(f, "+ New fleet") {
			t.Errorf("%s: it offers a new fleet:\n%s", name, f)
		}
	}
}
