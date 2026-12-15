package tui

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeMaker plans three lines and writes a file only in Apply, as the command's does.
type fakeMaker struct {
	dir     string
	applied int
}

func (f *fakeMaker) Dir() string     { return f.dir }
func (f *fakeMaker) Teams() []string { return []string{"a builder", "a lead, a builder"} }
func (f *fakeMaker) Plan(dir string, team int) ([]string, error) {
	return []string{"write skein.toml  " + strings.Repeat("x", team)}, nil
}
func (f *fakeMaker) Apply(_ context.Context, dir string, _ int) error {
	f.applied++
	return os.WriteFile(dir+"/skein.toml", []byte("x"), 0o600)
}

// Nothing is written until "Set it up" is chosen: the folder stays empty through
// every step and its plan, and the fleet is written once, at the last.
//
// What it costs when this fails: a person who only looks at the new-fleet screens
// finds a roster in their folder that they never chose to set up.
func TestNewFleetWritesNothingUntilSetUp(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	mk := &fakeMaker{dir: dir}
	m := New(widgets.Look{Plain: true}).Making(mk)
	s := uitest.ModelScreen(m)
	r := uitest.Run(s, 80, 20, "n")
	if m.Screen() != ScreenNewFleet || !strings.Contains(r.Frame, "Where it lives") {
		t.Fatalf("n did not open the screens:\n%s", r.Frame)
	}
	for _, k := range []string{"enter", "j", "enter"} {
		r = uitest.Run(s, 80, 20, k)
	}
	if !strings.Contains(r.Frame, "What it writes") || !strings.Contains(r.Frame, "write skein.toml  xx") {
		t.Fatalf("the plan is not shown for a team of two:\n%s", r.Frame)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 || mk.applied != 0 {
		t.Fatalf("written before it was set up: %v, applied %d", es, mk.applied)
	}
	r = uitest.Run(s, 80, 20, "enter")
	if mk.applied != 1 || !strings.Contains(r.Frame, "the fleet is set up in") {
		t.Fatalf("set up wrote %d times:\n%s", mk.applied, r.Frame)
	}
	if _, err := os.Stat(dir + "/skein.toml"); err != nil {
		t.Errorf("the roster was not written: %v", err)
	}
	if uitest.Run(s, 80, 20, "enter"); m.Screen() != ScreenFleets {
		t.Errorf("enter after setting up stayed on screen %d", m.Screen())
	}
}

// esc steps back and leaves; e edits the folder, and its letters are text, not keys.
func TestNewFleetBackAndEditingTheFolder(t *testing.T) {
	t.Parallel()
	mk := &fakeMaker{dir: "/old"}
	m := New(widgets.Look{Plain: true}).Making(mk)
	s := uitest.ModelScreen(m)
	r := uitest.Run(s, 80, 20, "n", "e", "backspace", "backspace", "q", "n", "enter")
	if r.Quit || !strings.Contains(r.Frame, "/oqn") {
		t.Fatalf("typing took letters as keys, or lost them:\n%s", r.Frame)
	}
	if uitest.Run(s, 80, 20, "esc"); m.Screen() != ScreenFleets {
		t.Errorf("esc on the first step did not leave")
	}
}
