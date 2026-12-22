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

// warnRow is the overview's row on f's settings warnings: how many are new,
// in the attention colour, or how many there are, seen; no row where there
// are none, and the reason where they could not be read.
func (m *Model) warnRow(f Fleet) (row widgets.PanelRow, show bool) {
	if f.WarnWhy != "" {
		return widgets.PanelRow{Text: "settings warnings unread: " + f.WarnWhy, Dim: true}, true
	}
	fresh := 0
	for _, w := range f.Warnings {
		if !slices.Contains(m.warned[f.Name], w) {
			fresh++
		}
	}
	switch all := len(f.Warnings); {
	case fresh == 1:
		return widgets.PanelRow{Text: "1 new warning", Attn: true}, true
	case fresh > 1:
		return widgets.PanelRow{Text: strconv.Itoa(fresh) + " new warnings", Attn: true}, true
	case all == 1:
		return widgets.PanelRow{Text: "1 warning, seen", Dim: true}, true
	case all > 1:
		return widgets.PanelRow{Text: strconv.Itoa(all) + " warnings, seen", Dim: true}, true
	}
	return widgets.PanelRow{}, false
}
