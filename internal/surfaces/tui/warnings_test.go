package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A fleet's overview counts its settings warnings, and only there: new ones in
// the attention colour, seen ones dim, none where there are none, and the
// reason where they could not be read. Showing the overview marks the fleet.
//
// What it costs when this fails: a person never learns their settings carry a
// warning, or is told of the same one on every visit.
func TestWarningsAreCountedOnTheOverviewOnly(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		fleet Fleet
		want  string
	}{
		{"new", Fleet{Warnings: 1, NewWarnings: 1}, "1 new warning"},
		{"several new", Fleet{Warnings: 3, NewWarnings: 2}, "2 new warnings"},
		{"seen", Fleet{Warnings: 2}, "2 warnings, seen"},
		{"one seen", Fleet{Warnings: 1}, "1 warning, seen"},
		{"unread", Fleet{WarnWhy: "no roster"}, "settings warnings unread: no roster"},
		{"none", Fleet{}, ""},
	} {
		w := fourFleets()
		w.Fleets[1].Warnings, w.Fleets[1].NewWarnings, w.Fleets[1].WarnWhy = c.fleet.Warnings, c.fleet.NewWarnings, c.fleet.WarnWhy
		var marked []string
		m := New(widgets.Look{Plain: true}).OpenHere().Marking(func(f string) { marked = append(marked, f) }).Showing(w)
		frame := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
		if c.want != "" {
			uitest.Golden(t, "warnings-"+strings.ReplaceAll(c.name, " ", "-"), frame)
		}
		if got := strings.Contains(frame, "warning") && c.want != ""; c.want != "" && (!got || !strings.Contains(frame, c.want)) {
			t.Errorf("%s: the overview does not say %q:\n%s", c.name, c.want, frame)
		}
		if c.want == "" && strings.Contains(frame, "warning") {
			t.Errorf("%s: a fleet with no warnings names them:\n%s", c.name, frame)
		}
		if len(marked) == 0 || slices.Compact(slices.Clone(marked))[0] != "acme" || len(slices.Compact(slices.Clone(marked))) != 1 {
			t.Errorf("%s: showing acme's overview marked %v, not acme alone", c.name, marked)
		}
	}
	w := fourFleets()
	w.Fleets[1].Warnings, w.Fleets[1].NewWarnings = 2, 2
	if frame := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).Showing(w)), 80, 24).Frame; strings.Contains(frame, "warning") {
		t.Errorf("the Fleets screen counts warnings:\n%s", frame)
	}
}
