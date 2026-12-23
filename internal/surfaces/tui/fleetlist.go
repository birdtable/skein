package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// fleetRows is the Fleets screen: what needs you, a row each fleet skein knows,
// or why there are none, and what else there is.
func (m *Model) fleetRows() []widgets.PanelRow {
	rows := m.listRows()
	if more := m.elsePanel(); len(more) > 0 {
		rows = append(append(rows, widgets.PanelRow{}), more...)
	}
	return rows
}

// noneYet is whether skein knows no fleet and none is about to be listed.
func (m *Model) noneYet() bool {
	return len(m.world.Fleets) == 0 && m.world.Unread == "" && (m.world.Counted || m.src == nil) && len(m.madeRows()) == 0
}

// fresh is whether Fleets says what a fleet is: until the person has moved on,
// and never over what needs them, the Engine among it.
func (m *Model) fresh() bool {
	return !m.told && len(m.world.Needs) == 0 && !m.aboutEngine() && !m.noneYet()
}

// listRows is Fleets without what else there is.
func (m *Model) listRows() []widgets.PanelRow {
	var rows []widgets.PanelRow
	if m.fresh() {
		rows = append(append(rows, m.says("A fleet is the team of Claude Code agents one skein.toml names.", true)...), widgets.PanelRow{})
	}
	if l := m.leftRows(); len(l) > 0 {
		rows = append(append(rows, l...), widgets.PanelRow{})
	}
	if e := m.engineRows(m.sel == 0); len(e) > 0 {
		rows = append(append(rows, e...), widgets.PanelRow{})
	}
	if m.noneYet() {
		return append(rows, m.noneRows()...)
	}
	rows = append(rows, m.needRows()...)
	rows = append(rows, widgets.PanelRow{Text: fleetsTab, Head: true})
	switch {
	case m.unreadForEngine():
		return append(rows, widgets.PanelRow{Text: "Shown once the Engine is up.", Dim: true, Says: true})
	case m.world.Unread != "":
		for _, l := range m.world.unreadWords() {
			rows = append(rows, m.says(l, false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && !m.world.Counted && m.src != nil:
		rows = append(rows, widgets.PanelRow{Text: "reading your fleets…", Dim: true, Says: true})
		if m.slow {
			rows = append(rows, m.says("This takes longer than it should: the Engine may be busy. If it stays like this, press q and run skein doctor.", false)...)
		}
		return rows
	case len(m.world.Fleets) == 0 && len(m.madeRows()) > 0:
		rows = append(rows, widgets.PanelRow{Text: "None is set up yet.", Dim: true, Says: true})
		if m.offersNew() {
			rows = append(rows, m.newRows()...)
		}
		return rows
	}
	width := 10 // a short name's column, so the next stands clear of it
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
	rows, made := []widgets.PanelRow{{Text: needsHead + ", every fleet", Head: true}}, m.madeRows()
	if !m.world.Counted && m.world.Unread == "" || m.unreadForEngine() {
		if len(made) == 0 {
			return nil
		}
		return append(append(rows, made...), widgets.PanelRow{})
	}
	if m.aboutEngine() && len(m.world.Needs)+len(made) == 0 && m.world.noNeeds() == noNeed {
		return nil
	}
	if says := m.world.noNeeds(); len(m.world.Needs) == 0 && (len(made) == 0 || says != noNeed) {
		rows = append(rows, m.says(says, true)...)
	}
	for i, l := range m.world.needLines(m.world.Needs, false, m.width-6) {
		rows = append(rows, widgets.PanelRow{Text: l, Sel: m.engineRow()+i == m.sel})
	}
	return append(append(rows, made...), widgets.PanelRow{})
}

// needsHead heads the rows that need a person, on Fleets and an overview.
const needsHead = "Needs you"

// fleetsKeys is Fleets' own keys, as the agreed page has them.
func (m *Model) fleetsKeys(find widgets.Key) []widgets.Key {
	var out []widgets.Key
	if len(m.picks()) > 0 {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true})
		if m.canStartEngine() {
			out = append(out, widgets.Key{Cap: "↵", Words: names.Last(names.Start)})
		} else if !m.onEngine() { // a row this app can't act on names no key
			out = append(out, widgets.Key{Cap: "↵", Words: wordOpen})
		}
	}
	out = append(out, find)
	if m.maker != nil && !m.canStartEngine() {
		out = append(out, widgets.Key{Cap: "n", Words: "new fleet"})
	}
	return out
}

// newRows is the row that makes a new fleet, and with no fleet listed the one
// that adds a fleet whose skein.toml is there already.
func (m *Model) newRows() []widgets.PanelRow {
	rows := []widgets.PanelRow{{Text: "+ New fleet …", Sel: m.onNew()}}
	if m.offersAdd() {
		rows = append(rows, widgets.PanelRow{Text: "+ Add a fleet …   one that already has a skein.toml", Sel: m.onAdd()})
	}
	return rows
}

// noneRows is Fleets where skein knows no fleet: what one is, and how to get
// the first.
func (m *Model) noneRows() []widgets.PanelRow {
	rows := append(m.says("No fleets on this computer yet.", false), widgets.PanelRow{})
	rows = append(rows, m.says("A fleet is a team of Claude Code agents written down in one skein.toml: who they are, what they work on, who leads whom.", false)...)
	rows = append(rows, widgets.PanelRow{})
	if !m.offersNew() {
		return append(rows, m.says("skein fleet init makes one.", true)...)
	}
	return append(rows,
		widgets.PanelRow{Text: "New fleet …                 start one in a folder of yours", Sel: m.onNew()},
		widgets.PanelRow{Text: "Add a fleet …               one that already has a skein.toml", Sel: m.onAdd()})
}

// says is text as the screen's own words, over as many rows as it takes.
func (m *Model) says(text string, dim bool) []widgets.PanelRow {
	rows := m.wrap(text, dim)
	for i := range rows {
		rows[i].Says = true
	}
	return rows
}
