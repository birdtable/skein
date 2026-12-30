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
	for _, said := range warnings {
		w.Fleets[1].Settings.Warnings = append(w.Fleets[1].Settings.Warnings, Warning{Key: said, At: said})
	}
	return w
}

// A fleet's Settings row counts its warnings: those new since its settings were
// open told apart, none where there are none, and that they are unread where
// they could not be read. Settings says each in full.
//
// What it costs when this fails: a person never learns their settings carry a
// warning, or takes one nobody could read for none.
func TestTheSettingsRowCountsTheWarnings(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		before []string // the warnings a person saw with the settings open
		now    World
		row    string
		opened []string
	}{
		{"never opened", nil, warnedAcme("", "a", "b"), "skein.toml · 2 warnings", []string{"2 warnings", "a", "b"}},
		{"several new", []string{"a"}, warnedAcme("", "a", "b", "c"), "skein.toml · 2 new warnings", []string{"3 warnings", "c"}},
		{"one new", []string{"a"}, warnedAcme("", "a", "b"), "skein.toml · 1 new warning", nil},
		{"seen", []string{"a", "b"}, warnedAcme("", "a", "b"), "skein.toml · 2 warnings, seen", nil},
		{"one seen", []string{"a", "b"}, warnedAcme("", "a"), "skein.toml · 1 warning, seen", nil},
		{"unread", nil, warnedAcme("no roster"), "skein.toml · warnings unread", []string{"settings warnings unread: no roster"}},
		{"none", nil, warnedAcme(""), "skein.toml", []string{"skein.toml has no warnings."}},
	} {
		m := New(widgets.Look{Plain: true}).OpenHere().Showing(warnedAcme("", c.before...))
		if c.before != nil {
			m.openSettings()
			m.back()
		}
		m.Showing(c.now)
		s := uitest.ModelScreen(m)
		row := ""
		for l := range strings.SplitSeq(uitest.Run(s, 80, 24).Frame, "\n") {
			if strings.Contains(l, "Settings …") {
				row = strings.TrimSpace(strings.Trim(strings.SplitN(l, "…", 2)[1], "│"))
			}
		}
		if row != c.row {
			t.Errorf("%s: the Settings row says %q, not %q", c.name, row, c.row)
		}
		m.openSettings()
		has(t, uitest.Run(s, 80, 24).Frame, c.opened...)
	}
	if frame := uitest.Run(uitest.ModelScreen(fleetsModel(warnedAcme("", "a", "b"))), 80, 24).Frame; strings.Contains(frame, "warning") {
		t.Errorf("the Fleets screen counts warnings:\n%s", frame)
	}
}

// Leaving a fleet's overview sees none of its warnings, since the row only
// counts them: opening its settings does.
//
// What it costs when this fails: a warning nobody read is told as seen.
func TestAWarningIsSeenOnceTheSettingsAreOpen(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).OpenHere().Showing(warnedAcme("", "a"))
	s := uitest.ModelScreen(m)
	if f := uitest.Run(s, 80, 24, "left", "right").Frame; !strings.Contains(f, "· 1 warning") || strings.Contains(f, "seen") {
		t.Errorf("a warning nobody read is seen:\n%s", f)
	}
	m.openSettings()
	if f := uitest.Run(s, 80, 24, "esc").Frame; !strings.Contains(f, "· 1 warning, seen") {
		t.Errorf("after its settings were open the warning is not seen:\n%s", f)
	}
}

// A fleet whose run-log lines wait for the forge says so on its overview, and
// one with none waiting says nothing of it.
//
// What it costs when this fails: lines a person wrote are missing from the run
// log and the app gives no reason.
func TestAFleetsOverviewSaysItsLinesWaitForTheForge(t *testing.T) {
	t.Parallel()
	const said = "2 run-log lines wait here"
	for _, waits := range []bool{true, false} {
		w := fourFleets()
		if waits {
			w.Fleets[1].Forge = said
		}
		m := New(widgets.Look{Plain: true}).OpenHere().Showing(w)
		if f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame; strings.Contains(f, said) != waits {
			t.Errorf("lines waiting %v, the overview says it %v:\n%s", waits, !waits, f)
		}
	}
}
