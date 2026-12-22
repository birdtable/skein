package tui

// The new-fleet screens: where the fleet lives, who is on it, what it writes,
// and setting it up. Nothing is written until the last is chosen, and what is
// written is the plan the third screen showed, through the one writer the
// command shares (the FleetMaker).

import (
	"context"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A FleetMaker works out and writes a new fleet. The command wires it to the
// same plan and writer skein init uses; a test hands in a fake.
type FleetMaker interface {
	// Dir is the folder offered first: the one the app was opened in.
	Dir() string
	// Teams is a plain word for each team size, 1 first.
	Teams() []string
	// Plan is the lines Apply would write for a team of team in dir, reading
	// only; an error is a reason it would write nothing.
	Plan(dir string, team int) ([]string, error)
	// Apply writes what Plan listed.
	Apply(ctx context.Context, dir string, team int) error
}

// nfStep is one of the new-fleet screens.
type nfStep int

const (
	stepWhere nfStep = iota
	stepWho
	stepWrites
	stepSetting
)

// newFleet is the screens' state.
type newFleet struct {
	step   nfStep
	dir    string
	typing bool   // the folder is being edited
	draft  string // what is typed so far
	team   int    // the chosen size minus one: the selected row of Who
	plan   []string
	no     string // why the plan would write nothing, "" where it would
	done   bool   // the writing ended
	failed string // why it did not finish, or ""
}

// Making is m offering fleets to be made through mk: the n key opens it.
func (m *Model) Making(mk FleetMaker) *Model {
	m.maker = mk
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

// newFleetScopes is the keys the step on show takes.
func (m *Model) newFleetScopes() []keys.Scope {
	switch {
	case m.nf.typing:
		return []keys.Scope{keys.Typing}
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
		m.nf.typing, m.nf.draft = true, m.nf.dir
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
		if d := strings.TrimSpace(m.nf.draft); d != "" {
			m.nf.dir = d
		}
		m.nf.typing = false
	case keys.CloseFind:
		m.nf.typing = false
	case keys.Backspace:
		if r := []rune(m.nf.draft); len(r) > 0 {
			m.nf.draft = string(r[:len(r)-1])
		}
	case keys.None:
		m.typeFolder(msg.Text)
	default:
		return false
	}
	return true
}

// typeFolder adds typed or pasted text to the folder being edited, up to its
// first line end or control character.
func (m *Model) typeFolder(text string) {
	if m.screen != ScreenNewFleet || !m.nf.typing {
		return
	}
	if at := strings.IndexFunc(text, func(r rune) bool { return r < ' ' }); at >= 0 {
		text = text[:at]
	}
	m.nf.draft += text
}

// stepBack is the step before, and Fleets from the first and from an ended
// writing. One under way has no step back.
func (m *Model) stepBack() {
	switch {
	case m.nf.step == stepWhere, m.nf.step == stepSetting && m.nf.done:
		m.back()
	case m.nf.step != stepSetting:
		m.nf.step--
	}
}

// stepOn is the next step. The third's is the writing, and there is none
// where the plan would write nothing.
func (m *Model) stepOn() tea.Cmd {
	switch m.nf.step {
	case stepWhere:
		m.nf.step = stepWho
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
		m.nf.step = stepSetting
		mk, dir, team, ctx := m.maker, m.nf.dir, m.nf.team+1, m.ctx
		if ctx == nil {
			ctx = context.Background() //nolint:forbidigo // a model with no reading has no caller's context to take
		}
		return func() tea.Msg { return appliedMsg{err: mk.Apply(ctx, dir, team)} }
	case stepSetting:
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
	}
}

// newFleetEdge is which step is on show, for the panel's top edge.
func (m *Model) newFleetEdge() string { return "step " + strconv.Itoa(int(m.nf.step)+1) + " of 4" }

// newFleetRows is the step on show.
func (m *Model) newFleetRows() []widgets.PanelRow {
	head := func(s string) []widgets.PanelRow { return []widgets.PanelRow{{Text: s, Head: true}} }
	switch m.nf.step {
	case stepWhere:
		if m.nf.typing {
			return append(append(head("Where it lives"), m.wrap(m.nf.draft+"▏", false)...), m.wrap("A folder that is there already.", true)...)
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
			return append(head("What it writes"), m.wrap("Nothing: "+m.nf.no+".", false)...)
		}
		rows := append(head("What it writes"), m.wrap("In "+m.nf.dir+":", true)...)
		for _, l := range m.nf.plan {
			rows = append(rows, m.wrap(l, false)...)
		}
		return rows
	case stepSetting:
	}
	switch {
	case !m.nf.done:
		return append(head("Setting up"), widgets.PanelRow{Text: "writing…", Dim: true})
	case m.nf.failed != "":
		return append(head("Setting up"), m.wrap("It did not finish: "+m.nf.failed, false)...)
	}
	return append(append(head("Setting up"), m.wrap("The fleet is written in "+m.nf.dir+".", false)...),
		m.wrap("Run skein setup --apply there: it sets this computer up for the fleet, and Fleets lists it.", false)...)
}

// newFleetTyped is the command that does what the step on show does, "" where
// the folder is not the one the app was opened in, since skein init writes
// where it is run.
func (m *Model) newFleetTyped() string {
	switch {
	case m.nf.dir != m.maker.Dir() || m.nf.typing || m.nf.no != "" && m.nf.step == stepWrites:
		return ""
	case m.nf.step == stepWhere:
		return "skein init"
	case m.nf.step == stepSetting && m.nf.done && m.nf.failed == "":
		return "skein setup --apply"
	}
	line := "skein init --team " + strconv.Itoa(m.nf.team+1)
	if m.nf.step == stepWrites {
		line += " --apply"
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
		return []widgets.Key{{Cap: "↵", Words: "next"}, {Cap: "e", Words: "edit"}, esc}
	case stepWho:
		return []widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "↵", Words: "next"}, esc}
	case stepWrites:
		if m.nf.no != "" {
			return []widgets.Key{esc}
		}
		return []widgets.Key{{Cap: "↵", Words: "set it up"}, esc}
	case stepSetting:
	}
	if m.nf.done {
		return []widgets.Key{{Cap: "↵", Words: wordFleets}}
	}
	return nil
}
