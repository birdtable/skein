package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"
)

// The help overlay lists every key of the screen it is opened on, so a key the
// bar leaves out for want of room is still named, beside the overlay's own.
//
// What it costs when this fails: at 80 columns the bar drops a key and nothing
// on the screen says the key is there.
func TestHelpListsTheKeysOfItsScreen(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		screen string
		open   []string
		want   []string
	}{
		{"Fleets", nil, []string{"find an agent", "move down", "the tab after", "close help"}},
		{"acme's overview", []string{"right"}, []string{"find an agent", "the tab after", "close help, then fleets"}},
		{"a new fleet's first step", []string{"n"}, []string{"edit the folder", "next", "close help, then back"}},
	} {
		f := uitest.Run(uitest.ModelScreen(fleetsModel(findFleets()).Making(&fakeMaker{dir: "/acme"})), 80, 24, append(c.open, "?")...).Frame
		for _, w := range c.want {
			if !strings.Contains(f, "   "+w) {
				t.Errorf("the help opened on %s lacks %q:\n%s", c.screen, w, f)
			}
		}
		keys := strings.Split(f, "\n")
		if n := strings.Count(strings.Join(keys[:len(keys)-1], "\n"), "?"); n != 1 {
			t.Errorf("the help opened on %s names ? %d times, not once:\n%s", c.screen, n, f)
		}
		if n := strings.Count(strings.Join(keys[:len(keys)-1], "\n"), "esc"); n != 1 || strings.Contains(f, "$ skein") {
			t.Errorf("the help opened on %s names esc %d times, not once, or a command of no screen:\n%s", c.screen, n, f)
		}
	}
}
