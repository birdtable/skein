package tui

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// warnedAcme is fourFleets with acme's settings warnings, or why they could
// not be read.
func warnedAcme(why string, warnings ...string) World {
	w := fourFleets()
	w.Fleets[1].Warnings, w.Fleets[1].WarnWhy = warnings, why
	return w
}

// A fleet's overview counts its settings warnings, and only there: new ones in
// the attention colour, seen ones dim, none where there are none, and the
// reason where they could not be read.
//
// What it costs when this fails: a person never learns their settings carry a
// warning, or takes one nobody could read for none.
func TestWarningsAreCountedOnTheOverviewOnly(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		before []string // the warnings a person saw on an earlier visit
		now    World
		want   string
	}{
		{"new", nil, warnedAcme("", "a"), "1 new warning"},
		{"several new", []string{"a"}, warnedAcme("", "a", "b", "c"), "2 new warnings"},
		{"seen", []string{"a", "b"}, warnedAcme("", "a", "b"), "2 warnings, seen"},
		{"one seen", []string{"a", "b"}, warnedAcme("", "a"), "1 warning, seen: skein fleet check lists them"},
		{"unread", nil, warnedAcme("no roster"), "settings warnings unread: no roster"},
		{"none", nil, warnedAcme(""), ""},
	} {
		m := New(widgets.Look{Plain: true}).OpenHere().Showing(warnedAcme("", c.before...))
		s := uitest.ModelScreen(m)
		uitest.Run(s, 80, 24, "left", "right")
		m.Showing(c.now)
		frame := uitest.Run(s, 80, 24).Frame
		if c.want == "" {
			if strings.Contains(frame, "warning") {
				t.Errorf("%s: a fleet with no warnings names them:\n%s", c.name, frame)
			}
			continue
		}
		uitest.Golden(t, "warnings-"+strings.ReplaceAll(c.name, " ", "-"), frame)
		if !strings.Contains(frame, c.want) {
			t.Errorf("%s: the overview does not say %q:\n%s", c.name, c.want, frame)
		}
	}
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(warnedAcme("", "agents/hub.toml sets no model", "b", "c", "d", "e"))
	if f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; !strings.Contains(f, "agents/hub.toml sets no model") || !strings.Contains(f, "2 more: skein fleet check lists them") {
		t.Errorf("new warnings are counted and never said:\n%s", f)
	}
	if frame := uitest.Run(uitest.ModelScreen(fleetsModel(warnedAcme("", "a", "b"))), 80, 24).Frame; strings.Contains(frame, "warning") {
		t.Errorf("the Fleets screen counts warnings:\n%s", frame)
	}
}

// A new warning stays new for as long as its overview is on show, whatever is
// read again meanwhile, and is seen once a person leaves that overview.
//
// What it costs when this fails: the first reading after the app opens turns a
// new warning dim before anyone has looked at it.
func TestAWarningIsNewUntilItsOverviewIsLeft(t *testing.T) {
	t.Parallel()
	w := warnedAcme("", "a")
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(w)
	s := uitest.ModelScreen(m)
	m.Update(worldMsg{world: w, counts: true})
	if f := uitest.Run(s, 80, 24, "?", "esc").Frame; !strings.Contains(f, "1 new warning") {
		t.Errorf("read again on show, acme's warning is no longer new:\n%s", f)
	}
	if f := uitest.Run(s, 80, 24, "enter", "esc").Frame; !strings.Contains(f, "1 warning, seen") {
		t.Errorf("acme's warning is still new after Start one agent and back:\n%s", f)
	}
	if f := uitest.Run(s, 80, 24, "esc", "enter").Frame; !strings.Contains(f, "1 warning, seen") {
		t.Errorf("left and opened again, acme's warning is still new:\n%s", f)
	}
}
