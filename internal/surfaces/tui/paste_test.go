package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Windows path pasted through a console that puts a NUL before each shifted
// character arrives whole, and a line end still ends it.
//
// What it costs when this fails: a person pastes C:\work\acme for a new fleet
// and the field stays empty, or says another folder than theirs.
func TestAPastedWindowsPathArrivesWhole(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"\x00C\x00:\\work\\\x00My\x00_acme\r\nrm": `C:\work\My_acme`,
		"code/acme\x1b[2J":                        "code/acme",
		"\x00":                                    "",
	} {
		if got := pasted(in); got != want {
			t.Errorf("%q is taken as %q, not %q", in, got, want)
		}
	}
	m := New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: "/"})
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 20, "n", "e")
	m.Update(tea.PasteMsg{Content: "\x00Acme\x00_web"})
	if f := uitest.Run(s, 80, 20).Frame; !strings.Contains(f, "Acme_web") {
		t.Errorf("the pasted folder did not arrive whole:\n%s", f)
	}
}

// Find and the start screen's filter take a paste as they take typing, and a
// screen that takes no text is not moved by one.
//
// What it costs when this fails: a person pastes an agent's name and nothing
// happens, with no word of why.
func TestFindAndStartTakeAPaste(t *testing.T) {
	t.Parallel()
	w := threeNeeds()
	w.Fleets[1].Names = []string{"hub", "builder-2"}
	m := New(widgets.Look{Plain: true}).Showing(w)
	s := uitest.ModelScreen(m)
	before := uitest.Run(s, 80, 24).Frame
	m.Update(tea.PasteMsg{Content: "builder-2"})
	if f := uitest.Run(s, 80, 24).Frame; f != before {
		t.Errorf("a paste on Fleets, which takes no text, changed it:\n%s", f)
	}
	uitest.Run(s, 80, 24, "/")
	m.Update(tea.PasteMsg{Content: "builder-2\n"})
	if f := uitest.Run(s, 80, 24).Frame; !strings.Contains(f, "/ builder-2▏") || strings.Contains(f, "hub ") {
		t.Errorf("Find did not take the pasted name:\n%s", f)
	}
	uitest.Run(s, 80, 24, "esc")
	m.openStart("acme")
	m.Update(tea.PasteMsg{Content: "builder"})
	if m.filter != "builder" {
		t.Errorf("the start screen's filter is %q after a paste, not builder", m.filter)
	}
}

// With the Engine down and no fleet read, the key bar opens on what ↵ does on
// the selected row, for a person; an app that can run nothing names no ↵.
//
// What it costs when this fails: the one thing to do on the screen is
// selected, and nothing says which key does it.
func TestTheBarNamesEnterOnTheEnginesRow(t *testing.T) {
	t.Parallel()
	w := World{Version: "v0.6.0", Engine: EngineDown, Unread: "the Engine isn't running"}
	read := func(m *Model) string {
		f := uitest.Run(uitest.ModelScreen(m), 80, 24).Frame
		if !strings.Contains(f, "▌› Start the Engine") {
			t.Fatalf("the Engine's row is not selected:\n%s", f)
		}
		lines := strings.Split(f, "\n")
		return lines[len(lines)-1]
	}
	acting := New(widgets.Look{Plain: true}).Reading(t.Context(), func(context.Context, bool) World { return w }).Showing(w).Acting(&recordingHand{})
	if bar := read(acting); !strings.HasPrefix(strings.TrimSpace(bar), "↵  start") {
		t.Errorf("the key bar does not open on ↵ start: %q", bar)
	}
	if bar := read(New(widgets.Look{Plain: true}).Showing(w)); strings.Contains(bar, "↵") {
		t.Errorf("an app that runs nothing offers ↵: %q", bar)
	}
}
