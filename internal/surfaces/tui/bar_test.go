package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The key bar gives up the typed command before any key but the movement ones:
// at 80 columns with fleets listed it names the new fleet, and
// at 62 a fleet's overview keeps its way back.
//
// What it costs when this fails: a person at a common width is shown a command to
// type and not the key that leaves the screen, or the one that makes a fleet.
func TestTheKeyBarKeepsItsKeysOverTheCommand(t *testing.T) {
	t.Parallel()
	foot := func(w int, press ...string) string {
		m := New(widgets.Look{Plain: true}).Showing(fourFleets()).Making(&fakeMaker{dir: "/work/shop"})
		lines := strings.Split(uitest.Run(uitest.ModelScreen(m), w, 24, press...).Frame, "\n")
		return lines[len(lines)-1]
	}
	for _, c := range []struct {
		name  string
		width int
		press []string
		want  []string
		typed bool
	}{
		{"Fleets at 80", 80, nil, []string{"↵  open", "/  find", "n  new fleet", "q  quit", "$ skein fleet"}, true},
		{"Fleets at 62", 62, nil, []string{"↵  open", "/  find", "q  quit"}, true},
		{"Fleets at 160", 160, nil, []string{"↑↓  move", "n  new fleet", "$ skein fleet"}, true},
		{"an overview at 62", 62, []string{"enter"}, []string{"esc  fleets", "↵  start …", "/  find", "q  quit"}, false},
		{"the plan at 62", 62, []string{"n", "enter", "enter"}, []string{"↵  write it", "esc  back", "q  quit"}, false},
	} {
		got := foot(c.width, c.press...)
		for _, k := range c.want {
			if !strings.Contains(got, k) {
				t.Errorf("%s: the bar lacks %q: %q", c.name, k, got)
			}
		}
		if strings.Contains(got, "$") != c.typed {
			t.Errorf("%s: the command shown is %v, not %v: %q", c.name, !c.typed, c.typed, got)
		}
	}
}

// A command that is just too long for its line still shows, the keys a blank
// closer together, and one a cell longer leaves the line to the keys.
//
// What it costs when this fails: the command is cut mid word, or a key that a
// person needs is left out for it.
func TestTheKeyBarDrawsCloserBeforeItDropsTheCommand(t *testing.T) {
	t.Parallel()
	bar := []widgets.Key{{Words: "type to filter"}, {Cap: "↑↓", Words: "move"}, {Cap: "↵", Words: "start"}, {Cap: "esc", Words: "back"}}
	look, line := widgets.Look{Plain: true}, "skein agent start api-fixer-2"
	if got := widgets.KeyBar(look, bar, line, 79); !strings.HasSuffix(got, "esc  back $ "+line) || !strings.Contains(got, "↑↓") {
		t.Errorf("at 79 the bar is %q", got)
	}
	if got := widgets.KeyBar(look, bar, line, 78); strings.Contains(got, "$") || !strings.Contains(got, "start") {
		t.Errorf("at 78 the bar is %q", got)
	}
}
