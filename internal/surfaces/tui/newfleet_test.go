package tui

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/birdtable/go-console/uitest"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/pageframe"
)

// fakeMaker plans three lines and writes a file only in Apply, as the command's does.
type fakeMaker struct {
	dir     string
	applied int
	added   []string // the folders whose fleet was added
	here    string
	lives   string // the folder as a person writes it, "" for as it was typed
	repo    initfleet.Repo
	tools   string
	placed  []string       // the folders whose repo was read
	asked   initfleet.Ask  // what was last written
	made    initfleet.Made // what writing it leaves
	commits int            // how often it was asked to commit
	refuses error          // why a commit is refused
}

func (f *fakeMaker) Dir() string          { return f.dir }
func (f *fakeMaker) Here() (string, bool) { return f.here, f.here != "" }
func (f *fakeMaker) Setups() []initfleet.Setup {
	return initfleet.Maker{}.Setups()
}

func (f *fakeMaker) Repo(_ context.Context, dir string) initfleet.Repo {
	f.placed = append(f.placed, dir)
	return f.repo
}
func (f *fakeMaker) Tools(context.Context) string { return f.tools }

func (f *fakeMaker) Check(a initfleet.Ask) (name, shown string, err error) {
	if a.Dir == "/gone" {
		return "", "", errors.New("there is no such folder")
	}
	if a.Name == "Shop!" {
		return "", "", errors.New("that is no fleet's name")
	}
	if f.lives != "" { // the folder's own name and words, where a test has them
		return cmp.Or(a.Name, path.Base(a.Dir)), f.lives, nil
	}
	return cmp.Or(a.Name, "shop"), a.Dir, nil
}

func (f *fakeMaker) Plan(_ context.Context, a initfleet.Ask) ([]initfleet.Line, error) {
	if a.Dir == "/taken" {
		return nil, errors.New("/taken/skein.toml is there already")
	}
	who := []string{"one agent, builder-1", "4 agents, a lead, 2 builders and e2e", "as " + a.From + " has them"}[a.Setup]
	return []initfleet.Line{
		{Name: "skein.toml", What: "at the folder's top: " + who},
		{Name: "docs/runs/", What: "the run log, where agents say what they do"},
		{Name: ".claude plugin", What: "skein's plugin for Claude, on this computer"},
		{Name: "Claude's trust", What: "each agent's folder, as it starts"},
	}, nil
}

func (f *fakeMaker) Apply(_ context.Context, a initfleet.Ask) (initfleet.Made, error) {
	f.applied, f.asked = f.applied+1, a
	if f.lives != "" { // the page's folder is on no disk
		return f.made, nil
	}
	return f.made, os.WriteFile(a.Dir+"/skein.toml", []byte("x"), 0o600)
}

func (f *fakeMaker) Commit(context.Context, initfleet.Made) error {
	f.commits++
	return f.refuses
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
	has(t, f, "Add a fleet", "1 of 3", "/src/crew", "$ skein fleet init")
	f = uitest.Run(s, 80, 24, "enter").Frame
	has(t, f, "2 of 3", "Puts crew, from ~/src/crew, on skein's own list", "never changed", "↵  add it")
	if len(mk.added) != 0 || strings.Contains(f, "--agents") {
		t.Errorf("it added %v before it was asked to, or names a new fleet's command:\n%s", mk.added, f)
	}
	f = uitest.Run(s, 80, 24, "enter").Frame
	has(t, f, "3 of 3", "crew is on skein's list", "run skein fleet start in")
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
		if f := uitest.Run(uitest.ModelScreen(m), 80, 24, "enter").Frame; !strings.Contains(f, why) || !strings.Contains(f, "1 of 3") || len(mk.added) != 0 {
			t.Errorf("%s is not said on the first step, or it added %v:\n%s", why, mk.added, f)
		}
	}
}

// Nothing is written until "Set it up" is chosen: the folder stays empty through
// every step and its plan, and the fleet is written once, at the last.
//
// What it costs when this fails: a person who only looks at the new-fleet screens
// finds a roster in their folder that they never chose to set up.
func TestNewFleetWritesNothingUntilSetUp(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	mk := &fakeMaker{dir: dir, made: initfleet.Made{Agents: []string{"lead", "builder"}, No: "git could not be read here"}}
	m := New(widgets.Look{Plain: true}).Making(mk)
	s := uitest.ModelScreen(m)
	r := uitest.Run(s, 80, 20, "n")
	if m.Screen() != ScreenNewFleet || !strings.Contains(r.Frame, "Where does it live?") {
		t.Fatalf("n did not open the screens:\n%s", r.Frame)
	}
	for _, k := range []string{"enter", "j", "enter"} {
		r = uitest.Run(s, 80, 20, k)
	}
	if !strings.Contains(r.Frame, "What setting up shop will write") || !strings.Contains(r.Frame, "4 agents, a lead, 2 builders and e2e") {
		t.Fatalf("the plan is not shown for the team picked:\n%s", r.Frame)
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 || mk.applied != 0 {
		t.Fatalf("written before it was set up: %v, applied %d", es, mk.applied)
	}
	r = uitest.Run(s, 80, 20, "enter")
	if mk.applied != 1 || !strings.Contains(r.Frame, "✓ skein.toml") {
		t.Fatalf("set up wrote %d times:\n%s", mk.applied, r.Frame)
	}
	if _, err := os.Stat(dir + "/skein.toml"); err != nil {
		t.Errorf("the roster was not written: %v", err)
	}
	for _, line := range []string{"git could not be read here", "git add skein.toml", `git commit -m "Add a skein fleet" skein.toml`} {
		if !strings.Contains(r.Frame, line) {
			t.Errorf("the end lacks the line %q to type:\n%s", line, r.Frame)
		}
	}
	if strings.Contains(r.Frame, "Commit it") || strings.Contains(r.Frame, "the Engine") {
		t.Errorf("the end offers a commit in a repo it could not read, or an Engine nobody saw:\n%s", r.Frame)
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
	if r.Quit || !strings.Contains(r.Frame, "/oqn   e to change") {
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
		{[]string{"esc"}, "/src/acme   e to change"},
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
	if !strings.Contains(r.Frame, "Nothing: /taken/skein.toml is there already.") || strings.Contains(r.Frame, "Set it up") {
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
	if !strings.Contains(f, "1 of 4") || !strings.Contains(f, "There is no such folder.") || strings.Contains(f, "$ skein fleet init") {
		t.Errorf("a folder that is not there passed the first step:\n%s", f)
	}
	f = uitest.Run(s, 80, 20, "e", "x", "enter").Frame
	if strings.Contains(f, "no such folder") {
		t.Errorf("another folder keeps the last one's refusal:\n%s", f)
	}
	if f = uitest.Run(s, 80, 20, "e", "backspace", "enter").Frame; !strings.Contains(f, "1 of 4") || !strings.Contains(f, "There is no such folder.") {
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
	if f := uitest.Run(s, 80, 20, "enter").Frame; !strings.Contains(f, "/code/acme   e to change") || strings.Contains(f, "$ skein fleet init") {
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
		if f := uitest.Run(s, 80, 20, "enter").Frame; !strings.Contains(f, "/code/acme   e to change") || strings.Contains(f, q+"code") {
			t.Errorf("the folder pasted in %s is shown with its quotes:\n%s", q, f)
		}
	}
}

// newFleetOf is the page's new fleet: acme, in a clean clone of its own repo.
func newFleetOf(t *testing.T) *fakeMaker {
	t.Helper()
	clean := 0
	made, err := initfleet.Maker{}.Apply(t.Context(), initfleet.Ask{Dir: isolate.TempDir(t), Name: "acme"}) // for the files a commit takes
	if err != nil {
		t.Fatal(err)
	}
	made.Dir, made.Repo, made.Branch, made.No = "", spec.Yes, "main", ""
	return &fakeMaker{dir: "/src/acme", lives: "~/Code/acme",
		repo:  initfleet.Repo{Is: spec.Yes, Origin: "acme/shop", Branch: "main", Changed: &clean},
		tools: "found claude 2.1.340, signed in · tmux 3.5 · Superset",
		made:  made}
}

// The steps before the write are the page's: where it lives, who is on it and
// what it will write.
//
// What it costs when this fails: a person makes their first fleet over screens
// that say something else than the agreed page.
func TestTheNewFleetStepsAreThePages(t *testing.T) {
	t.Parallel()
	for id, press := range map[string][]string{"2.2": {"n"}, "2.3": {"n", "enter"}, "2.4": {"n", "enter", "enter"},
		"2.5": {"n", "enter", "enter", "enter"}} {
		m := New(pageLook()).Making(newFleetOf(t)).Showing(World{Version: "v0.5", Engine: EngineUp, Counted: true})
		got := pageDraws(m, press...)
		pageframe.Same(t, id, got)
		uitest.Golden(t, "frame-"+id+"-80", got)
	}
}

// A fleet whose starts write no trust is not said to have its folders trusted.
//
// What it costs when this fails: the first agent waits at Claude's trust dialog,
// and the app said nothing would ask.
func TestAFleetThatWritesNoTrustSaysWhoDoes(t *testing.T) {
	t.Parallel()
	mk := newFleetOf(t)
	mk.made.AsksTrust = true
	m := New(pageLook()).Making(mk).Showing(World{Version: "v0.5", Engine: EngineUp, Counted: true})
	has(t, pageDraws(m, "n", "enter", "enter", "enter"), "made when it starts; you trust it in Claude")
}

// tab goes from the folder to the name and back, e changes the one it is on, and
// the name typed is the fleet's, in its command too. A name no fleet can have is
// refused under it, and one emptied is the folder's again.
//
// What it costs when this fails: a fleet can only be called what its folder is.
func TestTheNameIsTypedOverTheFolders(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	mk := &fakeMaker{dir: dir}
	s := uitest.ModelScreen(New(widgets.Look{Plain: true}).Making(mk))
	has(t, uitest.Run(s, 100, 24, "n", "tab").Frame, "shop   e to change")
	has(t, uitest.Run(s, 100, 24, "e", "-", "2", "enter").Frame, "shop-2   e to change", "$ skein fleet init --name shop-2")
	has(t, uitest.Run(s, 100, 24, "tab").Frame, "as you typed it")
	f := uitest.Run(s, 100, 24, "tab", "e", "ctrl+u", "S", "h", "o", "p", "!", "enter").Frame
	has(t, f, "That is no fleet's name.", "1 of 4")
	has(t, uitest.Run(s, 100, 24, "e", "ctrl+u", "enter").Frame, "shop   e to change", "$ skein fleet init")
	uitest.Run(s, 100, 24, "e", "2", "enter", "enter", "enter", "enter")
	if want := (initfleet.Ask{Dir: dir, Name: "shop2"}); mk.asked != want {
		t.Errorf("it wrote %+v, not %+v", mk.asked, want)
	}
}

// What was read of a folder is shown for that folder alone, and is said to be
// under way until it is there.
//
// What it costs when this fails: a person sets a fleet up in a folder the app
// says is a clean clone, when that was the folder before it.
func TestAFoldersRepoIsNeverAnothers(t *testing.T) {
	t.Parallel()
	m := New(widgets.Look{Plain: true}).Making(newFleetOf(t))
	m.openNewFleet()
	frame := func() string { return uitest.Run(uitest.ModelScreen(m), 80, 24).Frame }
	has(t, frame(), "reading it…", "looking for claude and a launcher…")
	m.Update(placedMsg{dir: "/another", repo: "not a git repo"})
	m.Update(toolsMsg{words: "found claude 2.1.340"})
	has(t, frame(), "reading it…", "found claude 2.1.340")
	m.Update(placedMsg{dir: m.nf.dir, repo: "a git repo"})
	has(t, frame(), "a git repo")
}

// Copy another fleet's setup asks whose, and that fleet's name reaches the
// write. esc goes back a list at a time. With no other fleet, or a list that was
// not read, it says which, and enter goes nowhere.
//
// What it costs when this fails: a person copies another fleet than the one they
// chose, or is told they have none when skein could not look.
func TestAnotherFleetsSetupIsCopied(t *testing.T) {
	t.Parallel()
	w := World{Counted: true, Engine: EngineUp, Fleets: []Fleet{
		{Name: "broken", Dir: "~/broken"},
		{Name: "acme", Dir: "~/src/acme", File: "/src/acme/skein.toml", Read: true},
		{Name: "tidy", Dir: "~/src/tidy", File: "/src/tidy/skein.toml", Read: true},
	}}
	dir := isolate.TempDir(t)
	mk := &fakeMaker{dir: dir}
	m := New(widgets.Look{Plain: true}).Making(mk).Showing(w)
	s := uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, "n", "enter", "down", "down", "enter").Frame
	has(t, f, "Whose setup?", "acme    ~/src/acme", "tidy    ~/src/tidy", "2 of 4")
	if strings.Contains(f, "~/broken") || strings.Contains(f, "$ skein fleet init") {
		t.Errorf("it offers a fleet that did not open, or names a command that copies none:\n%s", f)
	}
	has(t, uitest.Run(s, 80, 24, "down", "enter").Frame, "as tidy has them", "3 of 4")
	has(t, uitest.Run(s, 80, 24, "esc").Frame, "Whose setup?")
	has(t, uitest.Run(s, 80, 24, "esc").Frame, "Who's on it to begin with?")
	uitest.Run(s, 80, 24, "enter", "enter", "enter")
	if want := (initfleet.Ask{Dir: dir, Setup: 2, From: "tidy"}); mk.asked != want {
		t.Errorf("it wrote %+v, not %+v", mk.asked, want)
	}
	for says, w := range map[string]World{
		"There's no other fleet here to copy.": {Counted: true, Engine: EngineUp},
		"could not be read: No Engine.":        {Unread: "no Engine", Engine: EngineUp},
	} {
		m := New(widgets.Look{Plain: true}).Making(&fakeMaker{dir: dir}).Showing(w)
		has(t, uitest.Run(uitest.ModelScreen(m), 80, 24, "n", "enter", "down", "down", "enter", "enter").Frame, says, "2 of 4")
	}
}

// Back, chosen under the plan, goes back and writes nothing.
func TestBackUnderThePlanWritesNothing(t *testing.T) {
	t.Parallel()
	mk := newFleetOf(t)
	f := uitest.Run(uitest.ModelScreen(New(widgets.Look{Plain: true}).Making(mk)), 80, 24, "n", "enter", "enter", "down", "enter").Frame
	if mk.applied != 0 || !strings.Contains(f, "Who's on it to begin with?") {
		t.Errorf("Back wrote %d fleets, or did not go back:\n%s", mk.applied, f)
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

// The last step commits once, on the key, and only while the commit is lit.
// Leaving it commits nothing, and one refused says why in its own words, with
// the lines to type, and can be asked for again.
//
// What it costs when this fails: skein commits what a person left to themselves,
// or a hook's refusal is lost and they think it is done.
func TestOnlyTheKeyCommitsANewFleet(t *testing.T) {
	t.Parallel()
	to := []string{"n", "enter", "enter", "enter"}
	mk := newFleetOf(t)
	m := New(pageLook()).Making(mk)
	s := uitest.ModelScreen(m)
	if uitest.Run(s, 80, 24, to...); mk.commits != 0 {
		t.Fatalf("setting up committed %d times", mk.commits)
	}
	has(t, uitest.Run(s, 80, 24, "down").Frame, "▌› Leave it to me", "↵  leave it")
	if uitest.Run(s, 80, 24, "enter"); mk.commits != 0 || m.Screen() == ScreenNewFleet {
		t.Errorf("leaving it committed %d times, or stayed", mk.commits)
	}

	mk = newFleetOf(t)
	mk.refuses = errors.New("git commit: no ticket named")
	m = New(pageLook()).Making(mk)
	s = uitest.ModelScreen(m)
	f := uitest.Run(s, 80, 24, append(to, "enter")...).Frame
	has(t, f, "Not committed, and setup is as it was. git commit: no ticket named", "git add skein.toml", "not committed yet", "Commit it on main")
	mk.refuses = nil
	if uitest.Run(s, 80, 24, "enter"); mk.commits != 2 || m.Screen() == ScreenNewFleet {
		t.Errorf("asked again it committed %d times, or stayed", mk.commits)
	}
}

// While the commit is under way no key starts another or leaves, and where none
// is offered the reason and the lines to type stand in its place.
func TestACommitUnderWayIsLeftToEnd(t *testing.T) {
	t.Parallel()
	mk := newFleetOf(t)
	m := New(pageLook()).Making(mk)
	s := uitest.ModelScreen(m)
	uitest.Run(s, 80, 24, "n", "enter", "enter", "enter")
	m.nf.committing = true
	f := uitest.Run(s, 80, 24, "enter", "esc").Frame
	if has(t, f, "Committing…"); mk.commits != 0 || strings.Contains(f, "Commit it on") {
		t.Errorf("a second commit began, or is offered:\n%s", f)
	}

	mk = newFleetOf(t)
	mk.made.No = "this repo is on feature, not main"
	uitest.Run(uitest.ModelScreen(New(pageLook()).Making(mk)), 80, 24, "n", "enter", "enter", "enter", "enter")
	if mk.commits != 0 {
		t.Error("it committed where it offers none")
	}
	f = uitest.Run(uitest.ModelScreen(New(pageLook()).Making(mk)), 80, 24, "n", "enter", "enter", "enter").Frame
	if has(t, f, "skein leaves the commit to you: this repo is on feature, not main.", "To commit it yourself, in ~/Code/acme:"); strings.Contains(f, "Commit it on") {
		t.Errorf("it is offered:\n%s", f)
	}
}
