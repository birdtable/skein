package tui

// The last new-fleet screen: what setting the fleet up did, and the one commit
// skein offers, of the files it wrote, on this key and nowhere else.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The rows under what setup did, where it may be committed.
const (
	choiceCommit = iota
	choiceLeave
)

// The columns of the last screen: what was set up, and each choice before what
// it does.
const (
	didWidth  = 22
	doesWidth = 30
)

// saidLines is the most lines of git's own words the screen shows, so what to
// type under them stays on a small terminal.
const saidLines = 6

// committedMsg is the commit ended.
type committedMsg struct{ err error }

// offers is whether the commit is on offer: setup finished, and nothing is
// against it.
func (n *newFleet) offers() bool {
	return !n.adds && n.step == stepWriting && n.done && n.failed == "" && !n.committing && n.made.Repo == spec.Yes && n.made.No == ""
}

// commitOrLeave does the row chosen under what setup did.
func (m *Model) commitOrLeave() tea.Cmd {
	if m.nf.choice != choiceCommit {
		m.toReady(false)
		return nil
	}
	m.nf.committing, m.nf.refused = true, ""
	mk, ctx, made := m.maker, m.makerContext(), m.nf.made
	return func() tea.Msg { return committedMsg{err: mk.Commit(ctx, made)} }
}

// committed takes the end of the commit: one refused stays on the screen, with
// its reason, and setup is as it was.
func (m *Model) committed(err error) {
	if m.screen != ScreenNewFleet || !m.nf.committing {
		return
	}
	m.nf.committing = false
	if err != nil {
		m.nf.refused = err.Error()
		return
	}
	m.toReady(true)
}

// toReady goes to the new fleet's overview, which says it is ready, and whether
// its files are committed. One no reading lists yet is said on Fleets.
func (m *Model) toReady(committed bool) {
	if _, ok := m.world.find(m.nf.at.name); !ok {
		m.back()
		return
	}
	m.openFleet(m.nf.at.name)
	m.nf.ready, m.nf.committed = true, committed
}

// sawReady forgets that a new fleet is ready once one of its agents runs, or
// the person is on Fleets again: from then on its overview says how it is.
func (m *Model) sawReady() {
	if f, ok := m.world.find(m.nf.at.name); m.nf.ready && (!ok || !m.world.resting(f) || m.screen == ScreenFleets) {
		m.nf.ready = false
	}
}

// readyRows is what the overview of the fleet just set up says, none of any
// other's.
func (m *Model) readyRows(f Fleet) []widgets.PanelRow {
	n := &m.nf
	if !n.ready || n.at.name != f.Name {
		return nil
	}
	line := "✓ " + f.Name + " is ready"
	if len(n.made.Agents) > 0 {
		line += ": " + some(n.made.Agents)
	}
	line += "."
	if what := n.made.What(); n.committed && what == roster.FileName {
		line += " " + what + " is committed."
	} else if n.committed {
		line += " " + what + " are committed."
	}
	return m.says(line, false)
}

// setupRows is what setting the fleet up did, and what is left to a person.
func (m *Model) setupRows() []widgets.PanelRow {
	n := &m.nf
	rows := []widgets.PanelRow{{Text: "Setting up " + n.at.name, Head: true}, {}}
	switch {
	case !n.done:
		return append(rows, widgets.PanelRow{Text: "writing…", Dim: true})
	case n.failed != "":
		return append(rows, m.wrap("It did not finish: "+n.failed, false)...)
	}
	did := func(mark, what, how string) {
		rows = append(rows, widgets.PanelRow{Text: mark + " " + padTo(what, max(didWidth, ansi.StringWidth(what)+3)) + how})
	}
	who, folders := strconv.Itoa(len(n.made.Agents))+" agents", strconv.Itoa(len(n.made.Agents))+" agents' folders"
	if len(n.made.Agents) == 1 {
		who, folders = n.made.Agents[0], "1 agent's folder"
	}
	here := "skein's plugin for Claude"
	if m.world.Engine == EngineUp {
		here += " · the Engine"
	}
	starts := "made and trusted when it starts"
	if len(n.made.Agents) != 1 {
		starts = "made and trusted as each starts"
	}
	if n.made.AsksTrust {
		starts = strings.Replace(starts, "made and trusted", "made", 1) + "; you trust it in Claude"
	}
	did("✓", "skein.toml", who)
	did("✓", "run log", "docs/runs/")
	did("✓", "this computer", here)
	did("·", folders, starts)
	if n.made.Repo != spec.No {
		did("!", n.made.What(), "not committed yet")
	}
	rows = append(rows, widgets.PanelRow{})
	switch {
	case n.committing:
		return append(rows, m.wrap("Committing… The repo's hooks run, and a window may ask you to sign.", true)...)
	case n.made.Repo == spec.No:
		return append(rows, m.wrap("The folder is in no git repo, so there is nothing to commit.", true)...)
	case !n.offers():
		return append(rows, m.typeIt("skein leaves the commit to you: "+strings.TrimSuffix(n.made.No, ".")+".")...)
	case n.refused != "":
		said := m.wrap("Not committed, and setup is as it was. "+n.refused, false)
		if len(said) > saidLines {
			said = append(said[:saidLines], widgets.PanelRow{Text: "…", Dim: true})
		}
		rows = append(append(rows, said...), m.typeIt("")...)
		rows = append(rows, widgets.PanelRow{})
	}
	return append(rows,
		widgets.PanelRow{Text: padTo("Commit it on "+n.made.Branch, doesWidth) + "one commit, nothing pushed", Sel: n.choice == choiceCommit},
		widgets.PanelRow{Text: "Leave it to me", Sel: n.choice == choiceLeave})
}

// typeIt is why, where it is not "", and the lines that make the commit by hand.
func (m *Model) typeIt(why string) []widgets.PanelRow {
	var rows []widgets.PanelRow
	if why != "" {
		rows = m.wrap(why, false)
	}
	rows = append(rows, m.wrap("To commit it yourself, in "+m.nf.at.dir+":", true)...)
	for _, l := range m.nf.made.Typed() {
		rows = append(rows, m.wrap(l, false)...)
	}
	return rows
}
