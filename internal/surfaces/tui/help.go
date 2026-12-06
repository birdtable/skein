package tui

import (
	"strings"

	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// helpLines is the help overlay: a title, then each key of scopes from the table, its
// keys in one column and its words after, every line cut at width. A key the screen
// lacks is no row, so nothing shown is dead.
func helpLines(l widgets.Look, scopes []keys.Scope, width int) []string {
	rows := keys.For(scopes...)
	col := 0
	names := make([]string, len(rows))
	for i, b := range rows {
		names[i] = strings.Join(b.Keys, " ")
		col = max(col, ansi.StringWidth(names[i]))
	}
	out := []string{widgets.Strip(l, []widgets.Fact{{Value: "keys", Tone: ui.ToneStrong}}, width)}
	for i, b := range rows {
		pad := strings.Repeat(" ", col-ansi.StringWidth(names[i]))
		out = append(out, widgets.Strip(l, []widgets.Fact{{Label: names[i] + pad, Value: b.Help}}, width))
	}
	return out
}

// footFacts is the footer's line: each key of scopes that asks to be on it, with its words.
func footFacts(scopes []keys.Scope) []widgets.Fact {
	var out []widgets.Fact
	for _, b := range keys.For(scopes...) {
		if b.Foot {
			out = append(out, widgets.Fact{Label: b.Keys[0], Value: b.Help})
		}
	}
	return out
}
