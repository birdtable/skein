package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// fleetRows is the Fleets screen: a row each fleet skein knows, the selected
// one marked, or why there are none.
func (m *Model) fleetRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	if !m.told {
		rows = append(append(rows, m.wrap("A fleet is all the coding agents one skein.toml lists.", true)...), widgets.PanelRow{})
	}
	if l := m.leftRows(); len(l) > 0 {
		rows = append(append(rows, l...), widgets.PanelRow{})
	}
	if e := m.engineRows(m.sel == 0); len(e) > 0 {
		rows = append(append(rows, e...), widgets.PanelRow{})
	}
	rows = append(rows, m.needRows()...)
	rows = append(rows, widgets.PanelRow{Text: "All fleets", Head: true})
	switch {
	case m.unreadForEngine():
		return append(rows, widgets.PanelRow{Text: "Shown once the Engine is up.", Dim: true})
	case m.world.Unread != "":
		for _, l := range m.world.unreadWords() {
			rows = append(rows, m.wrap(l, false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && !m.world.Counted && m.src != nil:
		rows = append(rows, widgets.PanelRow{Text: "reading your fleets…", Dim: true})
		if m.slow {
			rows = append(rows, m.wrap("This takes longer than it should: the Engine may be busy. If it stays like this, press q and run skein doctor.", false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && len(m.madeRows()) > 0:
		rows = append(rows, widgets.PanelRow{Text: "None is set up yet.", Dim: true})
		if m.offersNew() {
			rows = append(rows, m.newRows()...)
		}
		return rows
	case len(m.world.Fleets) == 0:
		if m.offersNew() {
			return append(append(rows, widgets.PanelRow{Text: "skein knows no fleet yet.", Dim: true}), m.newRows()...)
		}
		return append(rows, widgets.PanelRow{Text: "skein knows no fleet yet. skein fleet init makes one.", Dim: true})
	}
	width := 0
	for _, f := range m.world.Fleets {
		width = max(width, ansi.StringWidth(f.Name))
	}
	for i, f := range m.world.Fleets {
		rows = append(rows, widgets.PanelRow{Text: m.world.fleetLine(f, width), Sel: m.engineRow()+len(m.world.Needs)+i == m.sel})
	}
	if m.offersNew() {
		rows = append(rows, m.newRows()...)
	}
	return rows
}

// unreadForEngine is whether no fleet was read and the row that starts the
// Engine, above them, says why and what to do: nothing under it says so again.
func (m *Model) unreadForEngine() bool { return m.world.Unread != "" && m.engineRow() == 1 }

// needRows is what needs you across every fleet, oldest first, each row a
// pick, then each fleet still to be set up, or the one line that says nothing
// does, or that nobody could tell. Until the counts come, and while the
// Engine's row says why nothing was read, it is the fleets to set up alone.
func (m *Model) needRows() []widgets.PanelRow {
	rows, made := []widgets.PanelRow{{Text: needsHead, Head: true}}, m.madeRows()
	if !m.world.Counted && m.world.Unread == "" || m.unreadForEngine() {
		if len(made) == 0 {
			return nil
		}
		return append(append(rows, made...), widgets.PanelRow{})
	}
	if says := m.world.noNeeds(); len(m.world.Needs) == 0 && (len(made) == 0 || says != noNeed) {
		rows = append(rows, m.wrap(says, true)...)
	}
	for i, l := range m.world.needLines(m.world.Needs, false) {
		rows = append(rows, widgets.PanelRow{Text: l, Sel: m.engineRow()+i == m.sel})
	}
	return append(append(rows, made...), widgets.PanelRow{})
}

// needsHead heads the rows that need a person, on Fleets and an overview.
const needsHead = "Needs you"

// fleetsKeys is Fleets' own keys, with find where there is a fleet to find.
func (m *Model) fleetsKeys(find widgets.Key) []widgets.Key {
	mac, open := widgets.Key{Cap: "m", Words: "this computer"}, widgets.Key{Cap: "↵", Words: wordOpen}
	if m.canStartEngine() {
		open.Words = names.Last(names.Start)
	}
	var made []widgets.Key
	if m.maker != nil {
		made = []widgets.Key{{Cap: "n", Words: "new fleet"}}
	}
	if len(m.world.Fleets) > 0 {
		return append([]widgets.Key{{Cap: "↑↓", Words: wordMove, Least: true}, {Cap: "←→", Words: "fleet", Least: true}, open, find, mac}, made...)
	}
	if m.canStartEngine() || m.onNew() || m.onAdd() {
		made = append([]widgets.Key{open}, made...)
	}
	return append(made, mac)
}

// newRows is the row that makes a new fleet, and the one that adds a fleet
// whose skein.toml is there already.
func (m *Model) newRows() []widgets.PanelRow {
	return []widgets.PanelRow{
		{Text: "+ New fleet …", Sel: m.onNew()},
		{Text: "+ Add a fleet …   one that already has a skein.toml", Sel: m.onAdd()},
	}
}
