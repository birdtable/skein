package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"
)

// Every screen says how many agents run, need you, wait, are off and are down:
// a fleet's own screens for that fleet, and Find, This computer and the Engine's
// stop for every fleet together. Fleets says of each fleet what runs, needs you
// and is down, and leaves what waits and is off to its own screen. A fleet not read is counted apart,
// and an Engine that is down is one thing that needs you, however many fleets
// it is down for.
//
// What it costs when this fails: a person deep in one screen no longer sees
// that an agent went down or asks for them, or reads "nothing running" of a
// fleet nobody could read.
func TestEveryScreenCountsItsAgents(t *testing.T) {
	t.Parallel()
	w := findFleets()
	w.Fleets = []Fleet{
		{Name: "acme", Here: true, Agents: 28, Running: 6, NeedsYou: 2, Queued: 10, Off: 11, Down: 1, Read: true, Names: []string{"hub"}},
		{Name: "shop", Agents: 12, Running: 4, NeedsYou: 1, Off: 8, Read: true},
	}
	const acme, all = "6 running (2 need you) · 10 queued · 11 off · 1 down", "10 running (3 need you) · 10 queued · 19 off · 1 down"
	for _, c := range []struct {
		name string
		open func(*Model)
		want string
	}{
		{"Fleets", func(*Model) {}, "6 running (2 need you) · 1 down"},
		{"Find", func(m *Model) { m.finding = true }, all},
		{"This computer", func(m *Model) { m.screen = ScreenMac }, "acme  2   shop  1"}, // no count, as its page: the tabs say who needs a person
		{"the Engine's stop", func(m *Model) { m.screen = ScreenStop }, all},
		{"the overview", func(m *Model) { m.openFleet("acme") }, acme},
		{"Start one agent", func(m *Model) { m.fleet, m.screen = "acme", ScreenStart }, acme},
		{"Start NAME", func(m *Model) { m.fleet, m.screen, m.run.agent = "acme", ScreenStarting, "hub" }, acme},
		{"an agent's screen", func(m *Model) { m.openAgentIn("acme", "hub") }, acme},
	} {
		m := fleetsModel(w)
		c.open(m)
		if f := uitest.Run(uitest.ModelScreen(m), 100, 24).Frame; !strings.Contains(f, c.want) {
			t.Errorf("%s doesn't say %q:\n%s", c.name, c.want, f)
		}
	}
	for _, c := range []struct {
		name string
		w    World
		want string
	}{
		{"one fleet unread", World{Counted: true, Fleets: []Fleet{{Name: "acme", Read: true, Agents: 1}, {Name: "shop"}}}, "0 running · 1 fleet unread"},
		{"every fleet unread", World{Counted: true, Fleets: []Fleet{{Name: "acme"}}}, wordUnread},
		{"still reading", World{Fleets: []Fleet{{Name: "acme"}}}, wordReading},
		{"no fleet", World{Counted: true}, ""},
		{"the Engine down", World{Counted: true, Engine: EngineDown, Fleets: []Fleet{{Read: true, Running: 1, NeedsYou: 1}, {Read: true, Running: 1, NeedsYou: 1}}}, "2 open, tool calls refused (1 needs you)"},
	} {
		if got := c.w.total(); got != c.want {
			t.Errorf("%s: the total is %q, not %q", c.name, got, c.want)
		}
	}
}
