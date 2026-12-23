package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The app's mark is the banner's: ":" teal and "●" indigo, on either ground.
//
// What it costs when this fails: the app opens under a mark that is not
// skein's, or in one colour.
func TestTheAppsMarkIsTealAndIndigo(t *testing.T) {
	t.Parallel()
	l := appLook()
	for _, c := range []struct {
		dark       bool
		pair, lead string // the escapes of #22d3ee and #818cf8, then #0e7490 and #4f46e5
	}{
		{true, "38;2;34;211;238m:", "38;2;129;140;248m●"},
		{false, "38;2;14;116;144m:", "38;2;79;70;229m●"},
	} {
		l.Dark = c.dark
		if got := widgets.Brand(l, "v0.5.0", "", "", false, 80); !strings.Contains(got, c.pair) || !strings.Contains(got, c.lead) {
			t.Errorf("dark %v: the mark is %q, not teal then indigo", c.dark, got)
		}
	}
}
