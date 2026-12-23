package tui

import (
	"slices"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// fleetOverview is a fleet's own screen: who in it needs you and why, oldest
// first, its agents that don't run by state, what happened since the person
// last looked, what the count on its edge does not say, and its folder, then
// its actions; above them all, the Engine while it is down.
// The Engine's start, the needs and the actions are its rows that select.
func (m *Model) fleetOverview(f Fleet) []widgets.PanelRow {
	var needs, about []widgets.PanelRow
	lines := m.world.needLines(m.world.needsOf(f.Name), true, m.width-6)
	if len(lines) > 0 {
		needs = append(needs, widgets.PanelRow{Text: needsHead, Head: true})
	}
	for i, l := range lines {
		needs = append(needs, widgets.PanelRow{Text: l, Sel: m.topRow()+i == m.act})
	}
	if says := m.world.overview(f); says != "" {
		about = append(about, m.wrap(says, false)...)
	}
	top := m.engineRows(m.act == 0)
	if s, ok := m.fleetStart(); ok {
		top = m.fleetStartRows(f, s, m.act == 0)
	}
	rest := m.world.resting(f)
	if !rest && f.Dir != "" {
		about = append(about, widgets.PanelRow{Text: f.Dir, Dim: true})
	}
	acts := m.actionRows(f, m.act-m.topRow()-len(lines))
	if rest && !m.engine.doing {
		return slices.Concat([]widgets.PanelRow{{}}, spaced(m.leftRows(), m.restingRows(f), m.sinceRows(f)), top, acts)
	}
	var found []widgets.PanelRow
	if m.openedRuns {
		found = m.wrap(m.opened.Agent+" is running.", false)
	}
	return spaced(m.leftRows(), top, found, needs, m.world.runRows(f), m.world.restRows(f), m.sinceRows(f), about, acts)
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
		out = append(out, widgets.Key{Cap: "↵", Words: "start"})
	} else if _, ok := m.opens(); ok {
		f, _ := m.world.find(m.fleet)
		out = append(out, widgets.Key{Cap: "↵", Words: shownActions(f)[m.action()].verb})
	} else if verb := m.needVerb(); verb != "" {
		out = append(out, widgets.Key{Cap: "↵", Words: verb})
	}
	return out
}
