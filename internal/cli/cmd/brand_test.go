package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/ui"
)

// G-129: no banner for a screen reader. Under ACCESSIBLE a terminal that
// paints is drawn no mark and no block letters, which a screen reader reads
// a cell at a time; the caller prints its plain heading. Without it, the
// banner is drawn.
//
// What it costs when this fails: a person on a screen reader hears
// forty-odd braille and block cells before every command's first line.
func TestNoBannerForAScreenReader(t *testing.T) { //nolint:paralleltest // swaps the session (useConsole), so serial
	for _, accessible := range []bool{true, false} {
		var out strings.Builder
		useConsole(t, NewConsole(ui.On(ui.Terminal{Colour: true, Width: 96, Unicode: true, Accessible: accessible}), ui.Out(&out)))
		drew := Arrive("dev")
		if braille := strings.ContainsAny(out.String(), "⠢⠊⡨█"); drew != !accessible || braille != !accessible {
			t.Errorf("accessible %v: drew %v, printed %q", accessible, drew, out.String())
		}
	}
}
