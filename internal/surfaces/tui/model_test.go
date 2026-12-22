package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The root model starts, takes the terminal's size, draws a frame that fills it,
// and quits on q, through go-console's uitest.
//
// What it costs when this fails: bare skein opens a screen that never closes, or
// draws for a size it was never told, and every screen built on it does the same.
func TestRootQuits(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true})
	r := uitest.Run(uitest.ModelScreen(m), 60, 16)
	if r.Quit {
		t.Fatal("the root quit before a key")
	}
	if w, h := m.Size(); w != 60 || h != 16 {
		t.Errorf("the root holds %dx%d, not the window's 60x16", w, h)
	}
	if m.Screen() != ScreenFleets {
		t.Errorf("the root opened on screen %d", m.Screen())
	}
	lines := strings.Split(r.Frame, "\n")
	if len(lines) != 16 || !strings.HasPrefix(lines[0], " :● skein") || !strings.Contains(lines[15], "q  quit") {
		t.Errorf("the frame is not the brand line, the panel and the keys over 16 lines:\n%s", r.Frame)
	}
	if r := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true})), 60, 16, "q"); !r.Quit {
		t.Errorf("q did not quit:\n%s", r.Frame)
	}
	if r := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true})), 60, 16, "ctrl+c"); !r.Quit {
		t.Errorf("ctrl+c did not quit:\n%s", r.Frame)
	}
	if r := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true})), 60, 16, "x"); r.Quit {
		t.Errorf("x quit")
	}
}

// An error goes on the last line, in place of the keys.
func TestTheErrorLineTakesTheLastLine(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true})
	s := uitest.ModelScreen(m)
	uitest.Run(s, 60, 16)
	r := uitest.Feed(s, ErrMsg{Err: errors.New("the spool could not be read")})
	lines := strings.Split(r.Frame, "\n")
	if m.Err() != "the spool could not be read" || lines[len(lines)-1] != "the spool could not be read" {
		t.Errorf("the error line is %q:\n%s", m.Err(), r.Frame)
	}
}

// No frame is drawn for a size the terminal never said.
func TestNothingIsDrawnBeforeTheSize(t *testing.T) {
	t.Parallel()
	if v := New(widgets.Look{Plain: true}).View(); v != "" {
		t.Errorf("drawn before a size: %q", v)
	}
}
