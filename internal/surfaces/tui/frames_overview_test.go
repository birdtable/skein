package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// planned is m with what a start of fleet brings up read: s.
func planned(m *Model, s Soon) *Model {
	return m.Planning(func(context.Context, string) (Soon, bool) { return s, true })
}

// A fleet at rest is the agreed page's: this folder's says who its start brings
// up, another's where it is.
//
// What it costs when this fails: a person starts a fleet without knowing how
// many agents that starts, or the screen is not the one that was agreed.
func TestAFleetAtRestIsThePages(t *testing.T) {
	t.Parallel()
	for id, press := range map[string][]string{"1.2": nil, "5.2": {"right"}} {
		w := pageWorld()
		m := planned(pageApp(t, w).OpenHere(), Soon{Now: []string{"hub", "steward"}, Then: []Behind{{"e2e", "hub"}}, Later: 25})
		if cmd := m.Update(worldMsg{world: w, counts: true}); cmd == nil {
			t.Fatal("the overview at rest reads nothing")
		}
		m.Update(m.readSoonNow(t))
		frame := pageDraws(m, press...)
		uitest.Golden(t, "frame-"+id+"-80", frame)
		pageframe.Same(t, id, frame)
	}
}

// readSoonNow is the plan of the fleet on show, read at once.
func (m *Model) readSoonNow(t *testing.T) soonMsg {
	t.Helper()
	m.soon = soonRead{}
	cmd := m.readSoon()
	if cmd == nil {
		t.Fatal("the plan of a fleet at rest is not read")
	}
	msg, _ := cmd().(soonMsg)
	return msg
}

// What a start brings up is said in words that stay true for one agent, for
// none, and where some wait for room, and nothing is said where the plan could
// not be read or the fleet is another folder's.
//
// What it costs when this fails: the screen promises agents that won't start.
func TestWhatAStartBringsUp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		soon   Soon
		agents int
		want   []string
	}{
		"one":        {Soon{Now: []string{"hub"}}, 1, []string{"Start brings up hub now."}},
		"many":       {Soon{Now: []string{"a", "b", "c", "d"}, Room: 2}, 6, []string{"Start brings up a, b and 2 more now; 2 wait for room."}},
		"two leads":  {Soon{Now: []string{"a"}, Then: []Behind{{"b", "a"}, {"c", "b"}}, Room: 1}, 4, []string{"Start brings up a now, and b once a is ready, and c once b is ready; 1 waits for room."}},
		"one later":  {Soon{Now: []string{"a"}, Later: 1}, 2, []string{"Start brings up a now.", "The other starts when its lead gives it work."}},
		"some left":  {Soon{Now: []string{"a"}, Later: 2}, 4, []string{"Start brings up a now.", "2 more start when their lead gives them work."}},
		"one of two": {Soon{Now: []string{"a"}, Later: 1}, 4, []string{"Start brings up a now.", "1 more starts when its lead gives it work."}},
		"nobody":     {Soon{Later: 3}, 3, nil},
	} {
		if got := c.soon.says(c.agents); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, not %q", name, got, c.want)
		}
	}
	w := pageWorld()
	m := pageApp(t, w).Planning(func(context.Context, string) (Soon, bool) { return Soon{Now: []string{"hub"}}, false }).OpenHere().Showing(w)
	m.Update(m.readSoonNow(t))
	if f := pageDraws(m); strings.Contains(f, "brings up") || !strings.Contains(f, "None of acme's 28 agents is running.") {
		t.Errorf("a plan nobody could read is told:\n%s", f)
	}
	m.openFleet("shop")
	if m.readSoon() != nil {
		t.Error("another folder's fleet is planned, though its overview says nothing of it")
	}
}

// Settings says each warning in full, and Run log the log's end, scrolled by a
// row; esc goes back to the overview, on the row that opened it. A log nobody
// could read says why.
//
// What it costs when this fails: a warning is counted and never told, or the log
// opens on lines written hours ago.
func TestTheOverviewOpensWhatIsRead(t *testing.T) {
	t.Parallel()
	w := pageWorld()
	lines := []string{"the first line"}
	for range 40 {
		lines = append(lines, "NOW (hub): at work")
	}
	lines = append(lines, "the last line")
	why := ""
	m := pageApp(t, w).Logging(func(context.Context, string) ([]string, string) { return lines, why }).OpenHere().Showing(w)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "down", "down", "down", "enter").Frame
	has(t, f, "╭─ Settings ─", "2 warnings", "skein.toml: 3 deny rules read the whole command line", "esc  back", "$ skein fleet check")
	f = uitest.Run(s, 80, 24, "esc").Frame
	has(t, f, "▌› Settings …        skein.toml · 2 warnings, seen")
	uitest.Run(s, 80, 24, "down")
	m.Update(m.openRunLog()())
	f = uitest.Run(s, 80, 24).Frame
	has(t, f, "╭─ Run log ─", "the last line")
	if strings.Contains(f, "the first line") {
		t.Errorf("42 lines fit in 24:\n%s", f)
	}
	keys := make([]string, 60)
	for i := range keys {
		keys[i] = "up"
	}
	has(t, uitest.Run(s, 80, 24, keys...).Frame, "the first line")
	has(t, uitest.Run(s, 80, 24, "esc").Frame, "▌› Run log …")
	lines, why = nil, "no remote"
	m.Update(m.openRunLog()())
	has(t, uitest.Run(s, 80, 24).Frame, "The run log is unread: no remote")
}
