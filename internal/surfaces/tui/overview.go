package tui

import (
	"slices"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// fleetOverview is a fleet's own screen: what happened since the person last
// looked and what runs, then its agents, those that need a person first, and its
// actions; above them, the start of the Engine while it is down, or the fleet's
// own where nothing runs. overPicks is its rows that select, in this order.
func (m *Model) fleetOverview(f Fleet) []widgets.PanelRow {
	if m.follows() {
		return m.followRows(f)
	}
	stop := m.stopOn(f)
	if m.stops() {
		return m.standDownRows(f, stop)
	}
	if kept := m.stopKept(f); len(kept) > 0 {
		return m.keptRows(f, stop, kept)
	}
	if end := m.endOn(f); end != nil {
		return m.startedOverview(f, end)
	}
	on, _ := m.overOn()
	top := m.engineRows(on.kind == overTop && m.act == 0)
	if s, ok := m.fleetStart(); ok {
		top = m.fleetStartRows(f, s, m.act == 0)
	}
	acts := m.actionRows(f, func(a action) bool { return on.kind == overAct && on.act.opens == a.opens && m.act < m.acts() }, m.world.agentsAt(f)+3)
	since := append(m.sinceRows(f), m.forgeRows(f)...)
	needy, running := m.agentRowsOf(f)
	if m.queueStopped(f) {
		says := m.says(m.stoppedSays(f), false)
		if m.world.resting(f) {
			says = append(m.restingRows(f), says...)
		}
		engine := []widgets.PanelRow{{Text: "Open the Engine …", Sel: on.kind == overEngine}}
		return append([]widgets.PanelRow{{}}, spaced(m.leftRows(), since, says, slices.Concat(top, engine, acts), needy, running)...)
	}
	if m.world.resting(f) && stop != nil {
		return slices.Concat(spaced(m.leftRows(), m.stoppedRows(stop)), top, acts)
	}
	if m.world.resting(f) && !m.engine.doing {
		rows := slices.Concat(spaced(m.leftRows(), since, m.restingRows(f)), top, acts)
		if m.readyRows(f) == nil {
			return append([]widgets.PanelRow{{}}, rows...)
		}
		return rows
	}
	found, about := m.aboutFleet(f)
	if stop != nil {
		since = append(m.stoppedRows(stop), since...)
	}
	if f.Read && f.Agents > 0 {
		since = append(since, m.says(m.world.running(f), false)...)
	}
	for _, l := range m.world.waitsOn(f) {
		since = append(since, m.says(l, false)...)
	}
	return spaced(m.leftRows(), since, top, found, needy, running, about, acts)
}

// aboutFleet is that the agent asked for runs already, and what f is, with its
// folder.
func (m *Model) aboutFleet(f Fleet) (found, about []widgets.PanelRow) {
	if m.openedRuns {
		found = m.wrap(m.opened.Agent+" is running.", false)
	}
	if says := m.world.overview(f); says != "" {
		about = append(about, m.wrap(says, false)...)
		if f.Dir != "" {
			about = append(about, widgets.PanelRow{Text: f.Dir, Dim: true})
		}
	}
	return found, about
}

// forgeRows is that the forge refuses skein while run-log lines of f wait here.
func (m *Model) forgeRows(f Fleet) []widgets.PanelRow {
	if f.Forge == "" {
		return nil
	}
	return m.says(f.Forge, false)
}

// spaced is parts one after another, a blank row after each that has rows.
func spaced(parts ...[]widgets.PanelRow) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for _, part := range parts {
		if len(part) > 0 {
			rows = append(append(rows, part...), widgets.PanelRow{})
		}
	}
	return rows
}

// fleetKeys is an overview's own keys.
func (m *Model) fleetKeys() []widgets.Key {
	out := []widgets.Key{{Cap: capEsc, Words: wordFleets}, {Cap: "←→", Words: "fleet"}}
	if m.canStartEngine() {
		out = append(out, widgets.Key{Cap: "↵", Words: wordStart})
	} else if verb := m.rowVerb(); verb != "" {
		out = append(out, widgets.Key{Cap: "↵", Words: verb})
	} else if _, ok := m.opens(); ok {
		out = append(out, widgets.Key{Cap: "↵", Words: m.openVerb()})
	} else if verb := m.needVerb(); verb != "" {
		out = append(out, widgets.Key{Cap: "↵", Words: verb})
	}
	return out
}
