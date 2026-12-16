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

// Fleet maker's steps.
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
	done   bool   // setting up ended
	failed string // why it did not, or ""
}

// ScreenNewFleet is the new-fleet screens.
const ScreenNewFleet Screen = ScreenFleets + 1

// Making is m offering fleets to be made through mk: the n key opens it.
func (m *Model) Making(mk FleetMaker) *Model {
	m.maker = mk
	return m
}

// appliedMsg is setting up ended.
type appliedMsg struct{ err error }

func (m *Model) openNewFleet() {
	if m.maker == nil {
		return
	}
	m.nf = &newFleet{dir: m.maker.Dir()}
	m.screen, m.help, m.err = ScreenNewFleet, false, ""
}

func (m *Model) closeNewFleet() {
	m.nf, m.screen = nil, ScreenFleets
}

// nfKey takes a key on the new-fleet screens; it reports whether it was theirs.
func (m *Model) nfKey(msg tea.KeyPressMsg) tea.Cmd {
	nf := m.nf
	if nf.typing {
		switch msg.String() {
		case "enter":
			if d := strings.TrimSpace(nf.draft); d != "" {
				nf.dir = d
			}
			nf.typing = false
		case "esc":
			nf.typing = false
		case "backspace":
			if r := []rune(nf.draft); len(r) > 0 {
				nf.draft = string(r[:len(r)-1])
			}
		default:
			nf.draft += msg.Text
		}
		return nil
	}
	a := keys.Lookup(msg.String(), m.nfScopes()...)
	switch a {
	case keys.Quit:
		return tea.Quit
	case keys.ToggleHelp:
		m.help = !m.help
	case keys.CloseHelp:
		m.help = false
	case keys.Down, keys.Up:
		nf.team = keys.Selection{Row: nf.team}.Move(a, len(m.maker.Teams()), 1).Row
	case keys.Edit:
		if nf.step == stepWhere {
			nf.typing, nf.draft = true, nf.dir
		}
	case keys.Back:
		m.err = ""
		if nf.step == stepWhere || nf.step == stepSetting {
			if nf.step == stepWhere || nf.done {
				m.closeNewFleet()
				return m.read(true)
			}
			return nil
		}
		nf.step--
	case keys.Next:
		return m.nfNext()
	case keys.None, keys.Left, keys.Right, keys.Park, keys.Job, keys.NewFleet:
	}
	return nil
}

func (m *Model) nfNext() tea.Cmd {
	nf := m.nf
	switch nf.step {
	case stepWhere:
		nf.step = stepWho
	case stepWho:
		lines, err := m.maker.Plan(nf.dir, nf.team+1)
		if err != nil {
			m.err = err.Error()
			return nil
		}
		m.err, nf.plan, nf.step = "", lines, stepWrites
	case stepWrites:
		nf.step, nf.done, nf.failed = stepSetting, false, ""
		mk, dir, team, ctx := m.maker, nf.dir, nf.team+1, m.ctx
		if ctx == nil {
			ctx = context.Background() //nolint:forbidigo // a model with no reading has no caller's context to take
		}
		return func() tea.Msg { return appliedMsg{err: mk.Apply(ctx, dir, team)} }
	case stepSetting:
		if nf.done {
			m.closeNewFleet()
			return m.read(true)
		}
	}
	return nil
}

func (m *Model) nfScopes() []keys.Scope {
	if m.help {
		return []keys.Scope{keys.Help, keys.All}
	}
	if m.nf.step == stepWho {
		return []keys.Scope{keys.Wizard, keys.Move, keys.All}
	}
	return []keys.Scope{keys.Wizard, keys.All}
}

// nfApplied takes the end of setting up.
func (m *Model) nfApplied(err error) {
	if m.nf == nil {
		return
	}
	m.nf.done = true
	if err != nil {
		m.nf.failed = err.Error()
	}
}

// nfRows is the screen on show.
func (m *Model) nfRows() (title string, rows []widgets.PanelRow) {
	nf := m.nf
	head := func(s string) widgets.PanelRow { return widgets.PanelRow{Text: s, Head: true} }
	dim := func(s string) widgets.PanelRow { return widgets.PanelRow{Text: s, Dim: true} }
	plain := func(s string) widgets.PanelRow { return widgets.PanelRow{Text: s} }
	switch nf.step {
	case stepWhere:
		rows = []widgets.PanelRow{head("Where it lives"), plain(nf.dir)}
		if nf.typing {
			rows[1] = plain(nf.draft + "▏")
			rows = append(rows, dim("enter keeps it, esc leaves it as it was"))
		} else {
			rows = append(rows, dim("e edits the folder; nothing is written yet"))
		}
	case stepWho:
		rows = []widgets.PanelRow{head("Who's on it")}
		for i, t := range m.maker.Teams() {
			rows = append(rows, widgets.PanelRow{Text: strconv.Itoa(i+1) + "   " + t, Sel: i == nf.team})
		}
	case stepWrites:
		rows = []widgets.PanelRow{head("What it writes")}
		for _, l := range nf.plan {
			rows = append(rows, plain(l))
		}
		rows = append(rows, dim("enter sets it up; until then nothing is written"))
	case stepSetting:
		rows = []widgets.PanelRow{head("Setting up")}
		switch {
		case nf.failed != "":
			rows = append(rows, plain("it did not finish: "+nf.failed), dim("esc goes back to the fleets"))
		case nf.done:
			rows = append(rows, plain("the fleet is set up in "+nf.dir), dim("enter goes back to the fleets"))
		default:
			rows = append(rows, dim("writing…"))
		}
	}
	return "New fleet", rows
}
