package tui

import (
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// fleetOverview is a fleet's own screen: who in it needs you and why, oldest
// first, its agents that don't run by state, what happened since the person
// last looked, what the count on its edge does not say, and its folder, then
// its warnings and its actions; above them all, the Engine while it is down.
// The Engine's start, the needs and the actions are its rows that select.
func (m *Model) fleetOverview(f Fleet) []widgets.PanelRow {
	var needs, about []widgets.PanelRow
	lines := m.world.needLines(m.world.needsOf(f.Name), true)
	if len(lines) > 0 {
		needs = append(needs, widgets.PanelRow{Text: needsHead, Head: true})
	}
	for i, l := range lines {
		needs = append(needs, widgets.PanelRow{Text: l, Sel: m.topRow()+i == m.act})
	}
	if says := m.world.overview(f); says != "" {
		about = append(about, m.wrap(says, false)...)
	}
	if f.Dir != "" {
		about = append(about, widgets.PanelRow{Text: f.Dir, Dim: true})
	}
	top := m.engineRows(m.act == 0)
	if s, ok := m.fleetStart(); ok {
		top = m.fleetStartRows(f, s, m.act == 0)
	}
	var rows, found []widgets.PanelRow
	if m.openedRuns {
		found = m.wrap(m.opened.Agent+" is running.", false)
	}
	for _, part := range [][]widgets.PanelRow{m.leftRows(), top, found, needs, m.world.runRows(f), m.world.restRows(f), m.sinceRows(f), about, m.warnRows(f), actionRows(f, m.act-m.topRow()-len(lines))} {
		if len(part) > 0 {
			rows = append(append(rows, part...), widgets.PanelRow{})
		}
	}
	return rows
}

// fleetKeys is an overview's own keys.
func (m *Model) fleetKeys() []widgets.Key {
	out := []widgets.Key{{Cap: capEsc, Words: wordFleets}, {Cap: "←→", Words: "fleet", Least: true}}
	if m.acts() > 1 {
		out = append(out, widgets.Key{Cap: "↑↓", Words: wordMove, Least: true})
	}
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
