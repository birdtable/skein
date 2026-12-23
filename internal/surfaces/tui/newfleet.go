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
	// Teams is a plain word for each team size, 1 first.
	Teams() []string
	// Check is the name a fleet in dir takes and dir as a person writes it, or
	// why no fleet can live there: dir is a file, or not there.
	Check(dir string) (name, shown string, err error)
	// Plan is the lines Apply would write for a team of team in dir, reading
	// only; an error is a reason it would write nothing.
	Plan(dir string, team int) ([]string, error)
	// Apply writes what Plan listed.
	Apply(ctx context.Context, dir string, team int) error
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

// newFleet is the screens' state.
type newFleet struct {
	adds   bool // it adds the fleet a folder has, and makes none
	step   nfStep
	dir    string
	bad    string    // why no fleet can live in dir, "" where one can or it was not asked
	at     madeFleet // the fleet dir would hold, once checked
	typing bool      // the folder is being edited
	cursor int       // where in draft the next letter goes, in letters
	draft  string    // what is typed so far
	team   int       // the chosen size minus one: the selected row of Who
	plan   []string
	no     string // why the plan would write nothing, "" where it would
	done   bool   // the writing ended
	failed string // why it did not finish, or ""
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
type appliedMsg struct{ err error }

// openNewFleet is the first new-fleet screen, on the folder the app was
// opened in.
func (m *Model) openNewFleet() {
	if m.maker != nil {
		m.nf, m.screen = newFleet{dir: m.maker.Dir()}, ScreenNewFleet
	}
}

// openAddFleet is the first screen of adding a fleet that is there, on the
// folder the app was opened in.
func (m *Model) openAddFleet() {
	if m.openNewFleet(); m.maker != nil {
		m.nf.adds = true
	}
}

// title is the screens' name, for the panel's top edge.
func (n *newFleet) title() string {
	if n.adds {
		return "Add a fleet"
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
	case m.nf.step == stepWho:
		return []keys.Scope{keys.Steps, keys.Rows, keys.All}
	}
	return []keys.Scope{keys.Steps, keys.All}
}

// newFleetKey takes a key on the new-fleet screens. It is whether the key was
// theirs.
func (m *Model) newFleetKey(a keys.Action, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.nf.typing {
		return nil, m.folderKey(a, msg)
	}
	switch a {
	case keys.Edit:
		m.nf.typing, m.nf.draft, m.nf.cursor = true, m.nf.dir, utf8.RuneCountInString(m.nf.dir)
	case keys.Down, keys.Up:
		m.nf.team = keys.Selection{Row: m.nf.team}.Move(a, len(m.maker.Teams()), 1).Row
	case keys.Back:
		m.stepBack()
	case keys.Next:
		return m.stepOn(), true
	default:
		return nil, false
	}
	return nil, true
}

// folderKey takes a key while the folder is edited: every letter is text.
func (m *Model) folderKey(a keys.Action, msg tea.KeyPressMsg) bool {
	switch a {
	case keys.Open:
		d := unquoted(strings.TrimSpace(m.nf.draft))
		if d == "" {
			return true // no folder to keep: the step says so
		}
		m.nf.dir, m.nf.typing = d, false
		m.checkWhere()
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
		return false
	}
	return true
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
	check := m.maker.Check
	if m.nf.adds {
		check = m.maker.Found
	}
	name, shown, err := check(m.nf.dir)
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
// writing. One under way has no step back.
func (m *Model) stepBack() {
	switch {
	case m.nf.step == stepWhere, m.nf.step == stepWriting && m.nf.done:
		m.back()
	case m.nf.step == stepWrites && m.nf.adds:
		m.nf.step = stepWhere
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
		plan, err := m.maker.Plan(m.nf.dir, m.nf.team+1)
		m.nf.plan, m.nf.no, m.nf.step = plan, "", stepWrites
		if err != nil {
			m.nf.no = err.Error()
		}
	case stepWrites:
		if m.nf.no != "" {
			return nil
		}
		m.nf.step = stepWriting
		mk, dir, team, ctx := m.maker, m.nf.dir, m.nf.team+1, m.ctx
		if ctx == nil {
			ctx = context.Background() //nolint:forbidigo // a model with no reading has no caller's context to take
		}
		if m.nf.adds {
			return func() tea.Msg { return appliedMsg{err: mk.Add(ctx, dir)} }
		}
		return func() tea.Msg { return appliedMsg{err: mk.Apply(ctx, dir, team)} }
	case stepWriting:
		if m.nf.done {
			m.back()
		}
	}
	return nil
}

// applied takes the end of the writing.
func (m *Model) applied(err error) {
	m.nf.done = true
	if err != nil {
		m.nf.failed = err.Error()
		return
	}
	// one found in this folder is set up now, and no longer said to wait for it
	m.made = slices.DeleteFunc(m.made, func(f madeFleet) bool { return f.dir == "" && f.name == m.nf.at.name })
	m.made = append(m.made, m.nf.at)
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
	return "step " + strconv.Itoa(at) + " of " + strconv.Itoa(of)
}

// newFleetRows is the step on show.
func (m *Model) newFleetRows() []widgets.PanelRow {
	head := func(s string) []widgets.PanelRow { return []widgets.PanelRow{{Text: s, Head: true}} }
	if m.nf.adds && m.nf.step != stepWhere {
		return m.addRows()
	}
	switch m.nf.step {
	case stepWhere:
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
		rows := head("Who's on it")
		for i, t := range m.maker.Teams() {
			rows = append(rows, widgets.PanelRow{Text: strconv.Itoa(i+1) + "   " + t, Sel: i == m.nf.team})
		}
		return rows
	case stepWrites:
		if m.nf.no != "" {
			return append(head("What it writes"), m.wrap("Nothing: "+strings.TrimSuffix(m.nf.no, ".")+".", false)...)
		}
		rows := append(head("What it writes"), m.wrap("In "+m.nf.dir+":", true)...)
		for _, l := range m.nf.plan {
			rows = append(rows, m.wrap(l, false)...)
		}
		return rows
	case stepWriting:
	}
	switch {
	case !m.nf.done:
		return append(head("Writing"), widgets.PanelRow{Text: "writing…", Dim: true})
	case m.nf.failed != "":
		return append(head("Writing"), m.wrap("It did not finish: "+m.nf.failed, false)...)
	}
	rows := append(head("Written"), m.wrap("The fleet is written in "+m.nf.dir+", and this computer is set up for it.", false)...)
	rows = append(rows, m.wrap("Put your repo's owner/name in its skein.toml, then run skein fleet start there to start its agents.", false)...)
	// skein commits nothing: the person's repo is theirs to write
	rows = append(rows, m.wrap("skein.toml and the run log in docs/runs aren't committed. To commit them, there:", false)...)
	rows = append(rows, m.wrap(commitAdd, false)...)
	return append(rows, m.wrap(commitSave, false)...)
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

// The lines that commit what a new fleet wrote, two since not every shell joins
// them.
const (
	commitAdd  = "git add skein.toml docs/runs"
	commitSave = `git commit -m "Add a skein fleet"`
)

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
	case m.nf.step == stepWhere:
		return initLine
	case m.nf.step == stepWriting && m.nf.done && m.nf.failed == "":
		return "skein fleet start"
	case m.nf.adds: // in a folder with a skein.toml it sets that fleet up
		return initLine
	}
	return initLine + " --agents " + strconv.Itoa(m.nf.team+1)
}

// newFleetKeys is the key bar's keys for the step on show.
func (m *Model) newFleetKeys() []widgets.Key {
	esc := widgets.Key{Cap: capEsc, Words: wordBack}
	switch m.nf.step {
	case stepWhere:
		if m.nf.typing {
			return []widgets.Key{{Cap: "↵", Words: "keep"}, {Cap: capEsc, Words: "leave as it was"}}
		}
		return []widgets.Key{{Cap: "↵", Words: "next"}, {Cap: "e", Words: "edit"}, esc}
	case stepWho:
		return []widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "↵", Words: "next"}, esc}
	case stepWrites:
		if m.nf.no != "" {
			return []widgets.Key{esc}
		}
		if m.nf.adds {
			return []widgets.Key{{Cap: "↵", Words: "add it"}, esc}
		}
		return []widgets.Key{{Cap: "↵", Words: "write it"}, esc}
	case stepWriting:
	}
	if m.nf.done {
		return []widgets.Key{{Cap: "↵", Words: wordFleets}}
	}
	return nil
}
