package tui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeMaker plans three lines and writes a file only in Apply, as the command's does.
type fakeMaker struct {
	dir     string
	applied int
	added   []string // the folders whose fleet was added
	here    string
}

func (f *fakeMaker) Dir() string          { return f.dir }
func (f *fakeMaker) Here() (string, bool) { return f.here, f.here != "" }
func (f *fakeMaker) Teams() []string      { return []string{"a builder", "a lead, a builder"} }
func (f *fakeMaker) Check(dir string) (name, shown string, err error) {
	if dir == "/gone" {
		return "", "", errors.New("there is no such folder")
	}
	return "shop", "~/src/shop", nil
}
func (f *fakeMaker) Plan(dir string, team int) ([]string, error) {
	if dir == "/taken" {
		return nil, errors.New("/taken/skein.toml is there already")
	}
	return []string{"skein.toml  " + strings.Repeat("x", team)}, nil
}
func (f *fakeMaker) Apply(_ context.Context, dir string, _ int) error {
	f.applied++
	return os.WriteFile(dir+"/skein.toml", []byte("x"), 0o600)
}

func (f *fakeMaker) Found(dir string) (name, shown string, err error) {
	if dir == "/gone" {
		return "", "", errors.New("this folder has no skein.toml")
	}
	return "crew", "~/src/crew", nil
}

func (f *fakeMaker) Add(_ context.Context, dir string) error {
	f.added = append(f.added, dir)
	return nil
}

// Add a fleet asks for the folder, says what it does before it does it, and
// adds the fleet once, writing no roster. Fleets then says it is set up, and
// no longer that this folder's fleet waits for it. A folder with none, or
// whose fleet is listed, is refused on the first step.
//
// What it costs when this fails: a person with a roster can't add it from the
// app, or the one they have is written over.
func TestAddAFleetTakesTheOneAFolderHas(t *testing.T) {
	t.Parallel()
	mk := &fakeMaker{dir: "/src/crew", here: "crew"}
	m := New(widgets.Look{Plain: true}).Making(mk).Showing(World{Counted: true, Engine: EngineUp})
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "down", "enter").Frame
	has(t, f, "Add a fleet", "step 1 of 3", "/src/crew", "$ skein fleet init")
	f = uitest.Run(s, 80, 24, "enter").Frame
	has(t, f, "step 2 of 3", "Puts crew, from ~/src/crew, on skein's own list", "never changed", "↵  add it")
	if len(mk.added) != 0 || strings.Contains(f, "--agents") {
		t.Errorf("it added %v before it was asked to, or names a new fleet's command:\n%s", mk.added, f)
	}
	f = uitest.Run(s, 80, 24, "enter").Frame
	has(t, f, "step 3 of 3", "crew is on skein's list", "run skein fleet start in")
	if !slices.Equal(mk.added, []string{"/src/crew"}) || mk.applied != 0 {
		t.Errorf("it added %v and wrote %d fleets", mk.added, mk.applied)
	}
	if f = uitest.Run(s, 80, 24, "enter").Frame; !strings.Contains(f, "crew is set up in ~/src/crew") || strings.Contains(f, "isn't set up yet") {
		t.Errorf("Fleets does not say crew is set up, or says it isn't too:\n%s", f)
	}
	for why, c := range map[string]struct {
		dir string
		w   World
	}{
		"This folder has no skein.toml.": {"/gone", World{Counted: true, Engine: EngineUp}},
		"Skein's list has crew already.": {"/src/crew", World{Counted: true, Engine: EngineUp, Fleets: []Fleet{{Name: "crew", Read: true}}}},
	} {
		mk := &fakeMaker{dir: c.dir}
		m := New(widgets.Look{Plain: true}).Making(mk).Showing(c.w)
		m.openAddFleet()
		if f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame; !strings.Contains(f, why) || !strings.Contains(f, "step 1 of 3") || len(mk.added) != 0 {
			t.Errorf("%s is not said on the first step, or it added %v:\n%s", why, mk.added, f)
		}
	}
}

// Nothing is written until "write it" is chosen: the folder stays empty through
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
	if !strings.Contains(r.Frame, "What it writes") || !strings.Contains(r.Frame, "skein.toml  xx") {
		t.Fatalf("the plan is not shown for a team of two:\n%s", r.Frame)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 || mk.applied != 0 {
		t.Fatalf("written before it was set up: %v, applied %d", es, mk.applied)
	}
	r = uitest.Run(s, 80, 20, "enter")
	if mk.applied != 1 || !strings.Contains(r.Frame, "The fleet is written in") || !strings.HasSuffix(r.Frame, "$ skein fleet start") {
		t.Fatalf("set up wrote %d times:\n%s", mk.applied, r.Frame)
	}
	if _, err := os.Stat(dir + "/skein.toml"); err != nil {
		t.Errorf("the roster was not written: %v", err)
	}
	for _, line := range []string{commitAdd, commitSave} {
		if !strings.Contains(r.Frame, line) {
			t.Errorf("the end lacks the line %q to type:\n%s", line, r.Frame)
		}
	}
	if strings.Contains(r.Frame, "Setting up") || !strings.Contains(r.Frame, "│ Written ") {
		t.Errorf("the end promises more than was written:\n%s", r.Frame)
	}
	const waits = "shop is set up in "
	if f := uitest.Run(s, 80, 20, "enter").Frame; m.Screen() != ScreenFleets || !strings.Contains(f, waits) || strings.Contains(f, "knows no fleet") {
		t.Errorf("Fleets does not say the fleet is set up and soon listed:\n%s", f)
	}
	m.Showing(fourFleets())
	if f := uitest.Run(s, 80, 20).Frame; strings.Contains(f, waits) {
		t.Errorf("Fleets lists shop and still says it will:\n%s", f)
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

// The folder is edited at its cursor, and one emptied is not kept: the step
// says what to do, and esc leaves the folder as it was.
//
// What it costs when this fails: a person retypes a whole path to mend its
// start, or clears the folder and makes the fleet in the old one.
func TestTheFolderIsEditedAtItsCursor(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: "/src/acme"})
	s := uitest.ModelScreen(m)
	for _, c := range []struct {
		press []string
		want  string
	}{
		{[]string{"n", "e", "left", "left", "x"}, "/src/acx▏me"},
		{[]string{"backspace", "right", "y"}, "/src/acmy▏e"},
		{[]string{"home", "left", "z"}, "z▏/src/acmye"},
		{[]string{"end", "right", "w"}, "z/src/acmyew▏"},
		{[]string{"left", "ctrl+u"}, "▏w"},
		{[]string{"end", "ctrl+u", "enter"}, "Type a folder, or press esc to leave it as it was."},
		{[]string{"esc"}, "│   /src/acme "},
	} {
		if f := uitest.Run(s, 80, 20, c.press...).Frame; !strings.Contains(f, c.want) {
			t.Errorf("after %q the step lacks %q:\n%s", c.press, c.want, f)
		}
	}
}

// A folder the plan refuses says why on the third step, and enter there
// writes nothing.
//
// What it costs when this fails: a person makes a fleet where there is one and
// learns it from a failed write.
func TestNewFleetRefusedWritesNothing(t *testing.T) {
	t.Parallel()
	mk := &fakeMaker{dir: "/taken"}
	m := New(widgets.Look{Plain: true}).Making(mk)
	s := uitest.ModelScreen(m)
	r := uitest.Run(s, 80, 20, "n", "enter", "enter")
	if !strings.Contains(r.Frame, "Nothing: /taken/skein.toml is there already.") || strings.Contains(r.Frame, "write it") {
		t.Errorf("the refusal is not said, or setting up is offered:\n%s", r.Frame)
	}
	if uitest.Run(s, 80, 20, "enter"); mk.applied != 0 {
		t.Errorf("enter on a refused plan wrote %d times", mk.applied)
	}
}

// A folder no fleet can live in is refused on the first step, in its own words,
// when it is kept and at enter, and another folder clears it.
//
// What it costs when this fails: a person goes through two more steps for a
// folder that is a file, or not there, and learns it at the write.
func TestNewFleetRefusesTheFolderOnTheFirstStep(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: "/gone"})
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 20, "n", "enter").Frame
	if !strings.Contains(f, "step 1 of 4") || !strings.Contains(f, "There is no such folder.") || strings.Contains(f, "$ skein fleet init") {
		t.Errorf("a folder that is not there passed the first step:\n%s", f)
	}
	f = uitest.Run(s, 80, 20, "e", "x", "enter").Frame
	if strings.Contains(f, "no such folder") {
		t.Errorf("another folder keeps the last one's refusal:\n%s", f)
	}
	if f = uitest.Run(s, 80, 20, "e", "backspace", "enter").Frame; !strings.Contains(f, "step 1 of 4") || !strings.Contains(f, "There is no such folder.") {
		t.Errorf("a folder that is not there was kept without a word:\n%s", f)
	}
}

// The folder takes a pasted path up to its line end, and the bar names no
// command for a folder that is not the one the app was opened in.
func TestNewFleetTakesAPastedFolder(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: "/"})
	s := uitest.ModelScreen(m)
	if f := uitest.Run(s, 80, 20, "n").Frame; !strings.HasSuffix(f, "$ skein fleet init") {
		t.Errorf("the first step does not name skein fleet init:\n%s", f)
	}
	uitest.Run(s, 80, 20, "e")
	m.Update(tea.PasteMsg{Content: "code/acme\nrm"})
	if f := uitest.Run(s, 80, 20, "enter").Frame; !strings.Contains(f, "│   /code/acme ") || strings.Contains(f, "$ skein fleet init") {
		t.Errorf("the pasted folder is not kept whole, or skein fleet init is named for it:\n%s", f)
	}
}

// A folder pasted as a file manager copies it, quotes and all, is kept and shown
// without them.
func TestNewFleetDropsTheQuotesRoundAPastedFolder(t *testing.T) {
	t.Parallel()
	for _, q := range []string{`"`, "'"} {
		m := New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: "/"})
		s := uitest.ModelScreen(m)
		uitest.Run(s, 80, 20, "n", "e", "backspace")
		m.Update(tea.PasteMsg{Content: q + "/code/acme" + q})
		if f := uitest.Run(s, 80, 20, "enter").Frame; !strings.Contains(f, "│   /code/acme ") || strings.Contains(f, q+"code") {
			t.Errorf("the folder pasted in %s is shown with its quotes:\n%s", q, f)
		}
	}
}

// The steps at 80 columns: who is on it, and what it writes.
func TestNewFleetGoldens(t *testing.T) {
	t.Parallel()
	for name, press := range map[string][]string{"newfleet-who-80": {"n", "enter", "j"}, "newfleet-writes-80": {"n", "enter", "j", "enter"}} {
		m := New(widgets.Look{Plain: true}).Showing(fourFleets()).Making(&fakeMaker{dir: "/work/acme"})
		uitest.Golden(t, name, uitest.Run(uitest.ModelScreen(m), 80, 16, press...).Frame)
	}
}

// A fleet still to be set up is under Needs you, with no "Nothing needs you."
// beside it, and one found in the folder the app was opened in is said there,
// until skein lists it, and never where the fleets were not read (R5).
//
// What it costs when this fails: a person makes a fleet, quits, and the app
// says skein knows none, or a fleet that is set up is said not to be.
func TestAFleetToSetUpNeedsYou(t *testing.T) {
	t.Parallel()
	const says = "This folder's fleet, acme, isn't set up yet: run skein fleet init."
	show := func(w World) string {
		w.Counted = true
		return uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: "/", here: "acme"}).Showing(w)), 100, 24).Frame
	}
	f := show(World{Engine: EngineUp})
	if got := rowsUnder(f, needsHead, 1); got != says || strings.Contains(f, noNeed) || !strings.Contains(f, "None is set up yet.") {
		t.Errorf("under Needs you is %q, not %q alone:\n%s", got, says, f)
	}
	for name, w := range map[string]World{"listed": fourFleets(), "unread": {Unread: "no Engine", Engine: EngineUp}, "Engine down": {Unread: "no Engine", Engine: EngineDown}} {
		if f := show(w); strings.Contains(f, "set up yet") {
			t.Errorf("%s: the fleet is said to be still to set up:\n%s", name, f)
		}
	}
}
