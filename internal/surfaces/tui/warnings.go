package tui

import (
	"slices"
	"strconv"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// leave holds fleet's warnings as seen: its overview named them, and the
// person has moved on. They are seen for as long as the app is open.
func (m *Model) leave(fleet string) {
	f, ok := m.world.find(fleet)
	if !ok || f.WarnWhy != "" {
		return
	}
	if m.warned == nil {
		m.warned = map[string][]string{}
	}
	m.warned[fleet] = f.Warnings
}

// warnShown is how many new warnings the overview says in full.
const warnShown = 3

// warnRows is the overview's rows on f's settings warnings: how many are new,
// in the attention colour, and what the first of them say, or how many there
// are, seen, and the command that lists them; no row where there are none, and
// the reason where they could not be read.
func (m *Model) warnRows(f Fleet) []widgets.PanelRow {
	if f.WarnWhy != "" {
		return []widgets.PanelRow{{Text: "settings warnings unread: " + f.WarnWhy, Dim: true}}
	}
	var fresh []string
	for _, w := range f.Warnings {
		if !slices.Contains(m.warned[f.Name], w) {
			fresh = append(fresh, w)
		}
	}
	count := func(n int, word string) string {
		if n == 1 {
			return "1 " + word
		}
		return strconv.Itoa(n) + " " + word + "s"
	}
	if len(f.Warnings) == 0 {
		return nil
	}
	if len(fresh) == 0 {
		return []widgets.PanelRow{{Text: count(len(f.Warnings), "warning") + ", seen: skein check lists them", Dim: true}}
	}
	rows := []widgets.PanelRow{{Text: count(len(fresh), "new warning"), Attn: true}}
	for _, w := range fresh[:min(len(fresh), warnShown)] {
		rows = append(rows, m.wrap(w, true)...)
	}
	if n := len(fresh) - warnShown; n > 0 {
		rows = append(rows, widgets.PanelRow{Text: strconv.Itoa(n) + " more: skein check lists them", Dim: true})
	}
	return rows
}
