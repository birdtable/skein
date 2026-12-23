package tui

// The new-fleet screens: where the fleet lives, who is on it, what it writes,
// and writing it. Nothing is written until the last is chosen, and what is
// written is the plan the third screen showed, through the one writer the
// command shares (the FleetMaker). Adding a fleet a folder has already is the
// same screens without who is on it: its skein.toml says, and is never written.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A FleetMaker works out and writes a new fleet. The command wires it to the
// same plan and writer skein init uses; a test hands in a fake.
type FleetMaker interface {
	// Dir is the folder offered first: the one the app was opened in.
	Dir() string
	// Here is the fleet whose skein.toml is in Dir, and false where there is
	// none or it can't be read.
	Here() (name string, ok bool)
	// Setups are who a fleet may begin with, the smallest first.
	Setups() []initfleet.Setup
	// Check is the name the fleet asked for takes and its folder as a person
	// writes it, or why it can't live there: a file, or not there.
	Check(a initfleet.Ask) (name, shown string, err error)
	// Repo is the git repo dir is in, and Tools what this computer has to run
	// a fleet on, on one line. Both start programs, so no key waits for them.
	Repo(ctx context.Context, dir string) initfleet.Repo
	Tools(ctx context.Context) string
	// Plan is what Apply would write for a, reading only; an error is a reason
	// it would write nothing. It starts git, as Repo does.
	Plan(ctx context.Context, a initfleet.Ask) ([]initfleet.Line, error)
	// Apply writes what Plan listed, and says what is there now.
	Apply(ctx context.Context, a initfleet.Ask) (initfleet.Made, error)
	// Commit commits what Apply wrote, or is why it did not. Only a person's key
	// on the last screen calls it.
	Commit(ctx context.Context, d initfleet.Made) error
	FleetFinder
}

// A FleetFinder adds a fleet that is there already.
type FleetFinder interface {
	// Found is the name of the fleet whose skein.toml is in dir and dir as a
	// person writes it, or why it can't be added: there is none, it can't be
	// read, or another fleet here has its name.
	Found(dir string) (name, shown string, err error)
	// Add puts dir's fleet on skein's list and makes this computer ready for
	// it, leaving its skein.toml as it is.
	Add(ctx context.Context, dir string) error
}

// nfStep is one of the new-fleet screens.
type nfStep int

const (
	stepWhere nfStep = iota
	stepWho
	stepWrites
	stepWriting
)

// nfField is a field of the first screen.
type nfField int

const (
	fieldFolder nfField = iota
	fieldName
)

// The rows under the plan.
const (
	choiceSet = iota
	choiceBack
	choices // how many there are
)

// newFleet is the screens' state.
type newFleet struct {
	adds   bool // it adds the fleet a folder has, and makes none
	step   nfStep
	dir    string
	name   string    // the name typed, "" for the folder's own
	field  nfField   // the one e changes
	repo   string    // the git repo dir is in, in words, "" while it is read
	tools  string    // what this computer has to run a fleet on, "" while it is read
	bad    string    // why no fleet can live in dir, "" where one can or it was not asked
	at     madeFleet // the fleet dir would hold, once checked
	typing bool      // the chosen field is being edited
	cursor int       // where in draft the next letter goes, in letters
	draft  string    // what is typed so far
	setup  int       // the selected row of who is on it
	copies bool      // the fleets to copy are on show, in place of who is on it
	other  string    // the fleet to copy, once one is chosen
	choice int       // the selected row under the plan: set it up, or back
	plan   []initfleet.Line
	no     string // why the plan would write nothing, "" where it would
	done   bool   // the writing ended
	failed string // why it did not finish, or ""

	made             initfleet.Made // what the writing left
	ready, committed bool           // its overview says it is ready, and that its files are committed
	committing       bool           // its commit is under way
	refused          string         // why it was not committed, or ""
}

// A madeFleet is a fleet the app wrote: its name, and its folder as a person
// writes it, "" for one found in the folder the app was opened in.
type madeFleet struct{ name, dir string }

// initLine sets this computer up for the fleet of the folder it runs in.
const initLine = "skein fleet init"

// madeRows is each fleet the app wrote, or found where it was opened, that
// Fleets does not list yet: one written here is set up, and listed at the next
// reading, and one found still has skein fleet init to run. Whether one found
// was set up is said only where the fleets skein knows were read (R5).
func (m *Model) madeRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	for _, f := range m.made {
		_, listed := m.world.find(f.name)
		switch {
		case listed, f.dir == "" && (!m.seen || m.world.Unread != ""):
		case f.dir == "":
			rows = append(rows, m.wrap("This folder's fleet, "+f.name+", isn't set up yet: run skein fleet init.", false)...)
		default:
			rows = append(rows, m.wrap(f.name+" is set up in "+f.dir+": Fleets lists it at the next reading.", false)...)
		}
	}
	return rows
}

// Making is m offering fleets to be made through mk, the n key opening it,
// and saying the one in this folder where it is still to be set up.
func (m *Model) Making(mk FleetMaker) *Model {
	m.maker = mk
	if mk == nil {
		return m
	}
	if name, ok := mk.Here(); ok {
		m.made = append(m.made, madeFleet{name: name})
	}
	return m
}

// appliedMsg is the writing ended.
type appliedMsg struct {
	made initfleet.Made // a new fleet's
	err  error
}

// placedMsg is what a folder's repo is, in words, and toolsMsg what this
// computer has. Each is a read that ended.
type (
	placedMsg struct{ dir, repo string }
	toolsMsg  struct{ words string }
)

// plannedMsg is the plan for what was asked, worked out.
type plannedMsg struct {
	ask  initfleet.Ask
	plan []initfleet.Line
	err  error
}

// openNewFleet is the first new-fleet screen, on the folder the app was
// opened in, its name and refusal said at once and its repo and this computer's
// programs once they are read.
func (m *Model) openNewFleet() tea.Cmd {
	if m.maker == nil {
		return nil
	}
	m.nf, m.screen = newFleet{dir: m.maker.Dir()}, ScreenNewFleet
	m.checkWhere()
	mk, ctx := m.maker, m.makerContext()
	return tea.Batch(m.readPlace(), func() tea.Msg { return toolsMsg{mk.Tools(ctx)} })
}

// makerContext is what the maker's reads and writes run under.
func (m *Model) makerContext() context.Context {
	if m.ctx == nil {
		return context.Background() //nolint:forbidigo // a model with no reading has no caller's context to take
	}
	return m.ctx
}

// readPlace reads the repo the folder chosen is in.
func (m *Model) readPlace() tea.Cmd {
	m.nf.repo = ""
	mk, dir, ctx := m.maker, m.nf.dir, m.makerContext()
	return func() tea.Msg { return placedMsg{dir: dir, repo: mk.Repo(ctx, dir).Words()} }
}

// ask is the fleet as it is asked for so far.
func (n *newFleet) ask() initfleet.Ask {
	a := initfleet.Ask{Dir: n.dir, Name: n.name, Setup: n.setup}
	if n.copies {
		a.From = n.other
	}
	return a
}

// readNewFleet takes a read of the maker's that ended, dropped where what it was of has
// changed since.
func (m *Model) readNewFleet(msg tea.Msg) {
	switch msg := msg.(type) {
	case placedMsg:
		if msg.dir == m.nf.dir {
			m.nf.repo = msg.repo
		}
	case toolsMsg:
		m.nf.tools = msg.words
	case plannedMsg:
		if msg.ask != m.nf.ask() || m.nf.step != stepWrites {
			return
		}
		m.nf.plan = msg.plan
		if msg.err != nil {
			m.nf.no = msg.err.Error()
		}
	}
}

// openAddFleet is the first screen of adding a fleet that is there, on the
// folder the app was opened in.
func (m *Model) openAddFleet() {
	if m.maker != nil {
		m.nf, m.screen = newFleet{adds: true, dir: m.maker.Dir()}, ScreenNewFleet
	}
}

// title is the screens' name, for the panel's top edge.
func (n *newFleet) title() string {
	if n.adds {
		return "Add a fleet"
	}
	if n.step != stepWhere {
		return "New fleet › " + n.at.name
	}
	return "New fleet"
}

// newFleetScopes is the keys the step on show takes.
func (m *Model) newFleetScopes() []keys.Scope {
	switch {
	case m.nf.typing:
		return []keys.Scope{keys.Edits}
	case m.nf.step == stepWhere:
		return []keys.Scope{keys.Folder, keys.Steps, keys.All}
	case m.nf.step == stepWho, m.nf.step == stepWrites && !m.nf.adds, m.nf.offers():
		return []keys.Scope{keys.Steps, keys.Rows, keys.All}
	}
	return []keys.Scope{keys.Steps, keys.All}
}

// newFleetKey takes a key on the new-fleet screens. It is whether the key was
// theirs.
func (m *Model) newFleetKey(a keys.Action, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.nf.typing {
		return m.fieldKey(a, msg)
	}
	switch a {
	case keys.Edit:
		m.nf.draft = m.nf.dir
		if m.nf.field == fieldName {
			m.nf.draft = m.nf.shownName()
		}
		m.nf.typing, m.nf.cursor = true, utf8.RuneCountInString(m.nf.draft)
	case keys.NextField:
		if !m.nf.adds {
			m.nf.field = fieldFolder + fieldName - m.nf.field
		}
	case keys.Down, keys.Up:
		if m.nf.step == stepWrites || m.nf.step == stepWriting {
			m.nf.choice = keys.Selection{Row: m.nf.choice}.Move(a, choices, 1).Row
			break
		}
		if m.nf.copies {
			m.moveOther(a)
			break
		}
		m.nf.setup = keys.Selection{Row: m.nf.setup}.Move(a, len(m.maker.Setups()), 1).Row
	case keys.Back:
		m.stepBack()
	case keys.Next:
		return m.stepOn(), true
	default:
		return nil, false
	}
	return nil, true
}

// shownName is the fleet's name as far as it is known: the one typed, or the
// folder's.
func (n *newFleet) shownName() string {
	if n.name != "" {
		return n.name
	}
	return n.at.name
}

// keepField keeps what was typed. A name emptied is the folder's own again, and
// a folder emptied is not kept: the step says so.
func (m *Model) keepField() tea.Cmd {
	d := strings.TrimSpace(m.nf.draft)
	if m.nf.field == fieldName {
		m.nf.name, m.nf.typing = d, false
		m.checkWhere()
		return nil
	}
	if d = unquoted(d); d == "" {
		return nil
	}
	m.nf.dir, m.nf.typing = d, false
	if m.checkWhere(); m.nf.adds {
		return nil
	}
	return m.readPlace()
}

// fieldKey takes a key while a field is edited: every letter is text.
func (m *Model) fieldKey(a keys.Action, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch a {
	case keys.Open:
		return m.keepField(), true
	case keys.CloseFind:
		m.nf.typing = false
	case keys.Backspace:
		if before, after := m.nf.halves(); len(before) > 0 {
			m.nf.set(before[:len(before)-1], after)
		}
	case keys.Clear:
		_, after := m.nf.halves()
		m.nf.set(nil, after)
	case keys.Left, keys.Right, keys.Home, keys.End:
		before, after := m.nf.halves()
		m.nf.cursor = map[keys.Action]int{
			keys.Left: max(len(before)-1, 0), keys.Right: len(before) + min(len(after), 1),
			keys.Home: 0, keys.End: len(before) + len(after),
		}[a]
	case keys.None:
		m.typeFolder(msg.Text)
	default:
		return nil, false
	}
	return nil, true
}

// unquoted is path without the one pair of quotes round it, as a file manager
// copies one.
func unquoted(path string) string {
	for _, q := range []string{`"`, "'"} {
		if len(path) > 1 && strings.HasPrefix(path, q) && strings.HasSuffix(path, q) {
			return path[1 : len(path)-1]
		}
	}
	return path
}

// typeFolder adds typed or pasted text to the folder being edited.
func (m *Model) typeFolder(text string) {
	if m.screen != ScreenNewFleet || !m.nf.typing {
		return
	}
	before, after := m.nf.halves()
	m.nf.set(append(before, []rune(text)...), after)
}

// halves is the folder being edited, cut at the cursor.
func (n *newFleet) halves() (before, after []rune) {
	r := []rune(n.draft)
	return slices.Clone(r[:n.cursor]), slices.Clone(r[n.cursor:])
}

// set is the folder being edited as before and after, the cursor between them.
func (n *newFleet) set(before, after []rune) {
	n.draft, n.cursor = string(before)+string(after), len(before)
}

// checkWhere is whether a fleet can live in the folder chosen, the reason kept
// where none can.
func (m *Model) checkWhere() bool {
	var name, shown string
	var err error
	if m.nf.adds {
		name, shown, err = m.maker.Found(m.nf.dir)
	} else {
		name, shown, err = m.maker.Check(m.nf.ask())
	}
	if _, listed := m.world.find(name); err == nil && m.nf.adds && listed {
		err = errors.New("skein's list has " + name + " already")
	}
	m.nf.at, m.nf.bad = madeFleet{name: name, dir: shown}, ""
	if err != nil {
		m.nf.bad = err.Error()
	}
	return err == nil
}

// stepBack is the step before, and Fleets from the first and from an ended
// writing. One under way has no step back, nor has its commit.
func (m *Model) stepBack() {
	switch {
	case m.nf.committing:
	case m.nf.step == stepWhere, m.nf.step == stepWriting && m.nf.done:
		m.back()
	case m.nf.step == stepWrites && m.nf.adds:
		m.nf.step = stepWhere
	case m.nf.step == stepWho && m.nf.copies:
		m.nf.copies = false
	case m.nf.step != stepWriting:
		m.nf.step--
	}
}

// stepOn is the next step. The third's is the writing, and there is none
// where the plan would write nothing, nor from the first in a folder no fleet
// can live in.
func (m *Model) stepOn() tea.Cmd {
	switch m.nf.step {
	case stepWhere:
		if m.checkWhere() {
			m.nf.step = stepWho
			if m.nf.adds {
				m.nf.step = stepWrites
			}
		}
	case stepWho:
		if m.maker.Setups()[m.nf.setup].Copy {
			if !m.nf.copies {
				m.nf.copies = true
				return nil
			}
			at, others := m.otherAt()
			if len(others) == 0 {
				return nil
			}
			m.nf.other = others[at].Name
		}
		m.nf.plan, m.nf.no, m.nf.choice, m.nf.step = nil, "", choiceSet, stepWrites
		mk, ask, ctx := m.maker, m.nf.ask(), m.makerContext()
		return func() tea.Msg {
			plan, err := mk.Plan(ctx, ask)
			return plannedMsg{ask: ask, plan: plan, err: err}
		}
	case stepWrites:
		return m.write()
	case stepWriting:
		switch {
		case m.nf.offers():
			return m.commitOrLeave()
		case m.nf.done && !m.nf.committing:
			m.back()
		}
	}
	return nil
}

// write begins what the third step lists, and is nil where that is back,
// refused or not worked out yet.
func (m *Model) write() tea.Cmd {
	mk, ask, ctx := m.maker, m.nf.ask(), m.makerContext()
	if m.nf.adds {
		m.nf.step = stepWriting
		return func() tea.Msg { return appliedMsg{err: mk.Add(ctx, ask.Dir)} }
	}
	if m.nf.choice == choiceBack {
		m.stepBack()
		return nil
	}
	if m.nf.no != "" || len(m.nf.plan) == 0 { // refused, or not worked out yet
		return nil
	}
	m.nf.step, m.nf.choice = stepWriting, choiceCommit
	return func() tea.Msg {
		made, err := mk.Apply(ctx, ask)
		return appliedMsg{made: made, err: err}
	}
}

// applied takes the end of the writing, and has the fleets read again, so the
// one written is listed when the person goes to it.
func (m *Model) applied(msg appliedMsg) tea.Cmd {
	m.nf.done, m.nf.made = true, msg.made
	if msg.err != nil {
		m.nf.failed = msg.err.Error()
		return nil
	}
	// one found in this folder is set up now, and no longer said to wait for it
	m.made = slices.DeleteFunc(m.made, func(f madeFleet) bool { return f.dir == "" && f.name == m.nf.at.name })
	m.made = append(m.made, m.nf.at)
	return m.readOnce()
}

// newFleetEdge is which step is on show, for the panel's top edge.
func (m *Model) newFleetEdge() string {
	at, of := int(m.nf.step)+1, 4
	if m.nf.adds { // it has no step for who is on it
		of = 3
		if m.nf.step > stepWho {
			at--
		}
	}
	return strconv.Itoa(at) + " of " + strconv.Itoa(of)
}

// newFleetRows is the step on show.
func (m *Model) newFleetRows() []widgets.PanelRow {
	head := func(s string) []widgets.PanelRow { return []widgets.PanelRow{{Text: s, Head: true}} }
	if m.nf.adds && m.nf.step != stepWhere {
		return m.addRows()
	}
	switch m.nf.step {
	case stepWhere:
		if !m.nf.adds {
			return m.whereRows()
		}
		if m.nf.typing {
			before, after := m.nf.halves()
			hint := "A folder that is there already."
			if strings.TrimSpace(m.nf.draft) == "" {
				hint = "Type a folder, or press esc to leave it as it was."
			}
			return append(append(head("Where it lives"), m.wrap(string(before)+"▏"+string(after), false)...), m.wrap(hint, true)...)
		}
		if m.nf.bad != "" {
			return append(append(head("Where it lives"), m.wrap(m.nf.dir, true)...), m.wrap(sentence(m.nf.bad), false)...)
		}
		return append(append(head("Where it lives"), m.wrap(m.nf.dir, false)...), m.wrap("Nothing is written until the last step.", true)...)
	case stepWho:
		return m.whoRows()
	case stepWrites:
		return m.writesRows()
	case stepWriting:
	}
	return m.setupRows()
}

// addRows is a step of adding a fleet after its folder: what that does, and
// how it ended.
func (m *Model) addRows() []widgets.PanelRow {
	name, dir := m.nf.at.name, m.nf.at.dir
	head, says := "What it does", []string{
		"Puts " + name + ", from " + dir + ", on skein's own list, so Fleets shows it.",
		"Writes skein's plugin on this computer, where it is missing.",
		"Its skein.toml is read and never changed, and no agent starts.",
	}
	switch {
	case m.nf.step != stepWriting:
	case !m.nf.done:
		return []widgets.PanelRow{{Text: "Adding", Head: true}, {Text: "adding " + name + "…", Dim: true}}
	case m.nf.failed != "":
		head, says = "Adding", []string{"It did not finish: " + m.nf.failed}
	default:
		head, says = "Added", []string{
			name + " is on skein's list, and this computer is set up for it. Its skein.toml is as it was.",
			"To start its agents, run skein fleet start in " + dir + ".",
		}
	}
	rows := []widgets.PanelRow{{Text: head, Head: true}}
	for _, s := range says {
		rows = append(rows, m.wrap(s, false)...)
	}
	return rows
}

// sentence is a reason as a line of its own: a capital first, a full stop last.
func sentence(s string) string {
	s = strings.TrimSuffix(s, ".") + "."
	if strings.HasPrefix(s, names.Tool+" ") { // a command is typed as it is
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// newFleetTyped is the command that does what the step on show does, "" where
// the folder is not the one the app was opened in, since skein init writes
// where it is run.
func (m *Model) newFleetTyped() string {
	switch {
	case m.nf.dir != m.maker.Dir() || m.nf.typing || m.nf.bad != "" || m.nf.no != "" && m.nf.step == stepWrites:
		return ""
	case m.nf.copies: // no command copies a setup
		return ""
	case m.nf.adds && m.nf.step == stepWriting && m.nf.done && m.nf.failed == "":
		return "skein fleet start"
	case m.nf.adds: // in a folder with a skein.toml it sets that fleet up
		return initLine
	}
	line := initLine
	if m.nf.name != "" {
		line += " --name " + m.nf.name
	}
	if s := m.maker.Setups(); m.nf.step != stepWhere && m.nf.setup < len(s) && s[m.nf.setup].Team > 1 {
		line += " --agents " + strconv.Itoa(s[m.nf.setup].Team)
	}
	if m.nf.step == stepWrites {
		line += " --dry-run" // it says the same and writes nothing, as this step
	}
	return line
}

// newFleetKeys is the key bar's keys for the step on show.
func (m *Model) newFleetKeys() []widgets.Key {
	esc := widgets.Key{Cap: capEsc, Words: wordBack}
	switch m.nf.step {
	case stepWhere:
		if m.nf.typing {
			return []widgets.Key{{Cap: "↵", Words: "keep"}, {Cap: capEsc, Words: "leave as it was"}}
		}
		edit, next := widgets.Key{Cap: "e", Words: "edit"}, widgets.Key{Cap: "↵", Words: "next"}
		if m.nf.adds {
			return []widgets.Key{next, edit, esc}
		}
		return []widgets.Key{{Cap: "tab", Words: "next field"}, edit, next, esc}
	case stepWho:
		return []widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "↵", Words: "next"}, esc}
	case stepWrites:
		if m.nf.adds {
			return []widgets.Key{{Cap: "↵", Words: "add it"}, esc}
		}
		if m.nf.no != "" {
			return []widgets.Key{esc}
		}
		does := "set up"
		if m.nf.choice == choiceBack {
			does = wordBack
		}
		return []widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "↵", Words: does}, esc}
	case stepWriting:
	}
	switch {
	case m.nf.offers():
		does := "commit"
		if m.nf.choice == choiceLeave {
			does = "leave it"
		}
		return []widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "↵", Words: does}}
	case m.nf.done && !m.nf.committing:
		return []widgets.Key{{Cap: "↵", Words: wordFleets}}
	}
	return nil
}
