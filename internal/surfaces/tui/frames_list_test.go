package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// pageApp is the app as a person has it, over w: it can start, make a fleet and
// list the commands.
func pageApp(t *testing.T, w World) *Model {
	t.Helper()
	return New(pageLook()).Reading(t.Context(), func(context.Context, bool) World { return w }).
		Making(&fakeMaker{dir: "/work/shop"}).Acting(&recordingHand{}).
		Listing([]Command{{Name: "Commands"}, {Name: "agent", Does: "every agent and its state"}, {Name: "agent start", Does: "start agents"}})
}

// The Fleets screen is the agreed page's: before the Engine ever ran, with no
// fleet, with three agents that need a person, and come back to.
//
// What it costs when this fails: the first screen a person sees is not the one
// that was agreed.
func TestFleetsIsThePages(t *testing.T) {
	t.Parallel()
	first := pageWorld()
	first.Engine = EngineNeverRan
	none := World{Version: "v0.5", Engine: EngineNeverRan, Counted: true, Computer: Computer{Claude: "claude 2.1.340", Accounts: "1 account", Disk: "664 GiB free"}}
	quiet := pageWorld()
	quiet.Fleets[0].Running, quiet.Fleets[0].Queued, quiet.Fleets[0].Off, quiet.Fleets[0].Down = 6, 10, 11, 1
	for _, c := range []struct {
		id    string
		world World
		here  bool // skein was typed in acme's folder, whose overview it opens
		press []string
	}{
		{"1.1", first, false, nil},
		{"2.1", none, false, nil},
		{"3.1", pageBusy(), false, nil},
		{"5.1", quiet, true, []string{"esc", "down"}},
	} {
		m := pageApp(t, c.world)
		if c.here {
			m.OpenHere()
		}
		frame := pageDraws(m.Showing(c.world), c.press...)
		uitest.Golden(t, "frame-"+c.id+"-80", frame)
		pageframe.Same(t, c.id, frame)
	}
}

// What of the machine was not read is said, a part nobody looked at is left out,
// and the Engine is never said to be up on a guess.
//
// What it costs when this fails: a full disk or a used up account reads as fine.
func TestTheMachinesRowSaysWhatWasNotRead(t *testing.T) {
	t.Parallel()
	fleets := []Fleet{{Name: "acme"}}
	for want, w := range map[string]World{
		"Engine unread · accounts unread · disk unread": {Fleets: fleets, Computer: Computer{Account: "accounts unread", Disk: "disk unread"}},
		"Engine not running · 12 GiB free":              {Fleets: fleets, Engine: EngineDown, Computer: Computer{Disk: "12 GiB free"}},
		"Engine at rest · 12 GiB free":                  {Fleets: []Fleet{{Name: "acme", Read: true}}, Counted: true, Engine: EngineDown, Computer: Computer{Disk: "12 GiB free"}},
		"claude unread · 12 GiB free":                   {Engine: EngineUp, Computer: Computer{Claude: "claude unread", Disk: "12 GiB free"}},
	} {
		if got := w.computerLine(); got != want {
			t.Errorf("the machine's row is %q, not %q", got, want)
		}
	}
}

// The rows under Something else open: this computer its screen, and every
// command the list of them, which scrolls to its end and no further, and esc
// goes back to the row.
//
// What it costs when this fails: a row on the first screen does nothing.
func TestSomethingElseOpens(t *testing.T) {
	t.Parallel()
	list := []Command{{Name: "Commands"}}
	for range 40 {
		list = append(list, Command{Name: "agent show", Does: "one agent"})
	}
	list = append(list, Command{Name: "version", Does: "this build"})
	m := pageApp(t, pageWorld()).Listing(list).Showing(pageWorld())
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "down", "down", "down", "down", "down", "enter")
	if m.Screen() != ScreenMac {
		t.Fatalf("↵ on This computer opened %v:\n%s", m.Screen(), m.View())
	}
	f := uitest.Run(s, 80, 24, "esc", "down", "enter").Frame
	has(t, f, "╭─ Every command ─", "agent show   one agent", "esc  fleets", "$ skein help")
	if strings.Contains(f, "this build") {
		t.Errorf("43 rows fit in 24:\n%s", f)
	}
	keys := make([]string, 60)
	for i := range keys {
		keys[i] = "down"
	}
	f = uitest.Run(s, 80, 24, keys...).Frame
	lines := strings.Split(f, "\n")
	if !strings.Contains(lines[len(lines)-3], "this build") {
		t.Errorf("the list does not stop at its last command:\n%s", f)
	}
	if uitest.Run(s, 80, 24, "esc"); m.Screen() != ScreenFleets || !m.onCommands() {
		t.Errorf("esc went to %v, not back to the row:\n%s", m.Screen(), m.View())
	}
}
