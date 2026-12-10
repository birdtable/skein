package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// helpRows is the help overlay's rows: each key of scopes from the table, its
// keys in one column and its words after. A key the screen lacks is no row, so
// nothing shown is dead.
func helpRows(scopes []keys.Scope) []widgets.PanelRow {
	bs := keys.For(scopes...)
	col := 0
	names := make([]string, len(bs))
	for i, b := range bs {
		names[i] = strings.Join(b.Keys, " ")
		col = max(col, ansi.StringWidth(names[i]))
	}
	out := make([]widgets.PanelRow, 0, len(bs))
	for i, b := range bs {
		out = append(out, widgets.PanelRow{Text: names[i] + strings.Repeat(" ", col-ansi.StringWidth(names[i])) + "   " + b.Help})
	}
	return out
}
