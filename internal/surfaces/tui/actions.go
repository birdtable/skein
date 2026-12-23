package tui

import (
	"strconv"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// An action is one row of a fleet's overview that a person can choose: its
// words, what it does in a few words after them, whether the overview shows
// it for the fleet, the screen ↵ opens, and the verb the key bar gives ↵ on it,
// ending in … where that screen asks more first. A row is added by one entry in
// overviewActions.
type action struct {
	label func(f Fleet) string
	says  func(f Fleet) string
	show  func(f Fleet) bool
	opens Screen
	verb  string
}

// overviewActions is the overview's actions, in the order they are drawn.
// An entry whose show is nil is a stub, drawn by none yet, since ↵ on it would
// do nothing: Stop is the stand-down's (its row and count, frame 6.1). The
// whole fleet's start is the overview's first row (fleetStart).
func overviewActions() []action {
	return []action{
		{
			label: func(Fleet) string { return "Start one agent …" },
			show:  func(f Fleet) bool { return f.Read && f.Agents > f.Running },
			opens: ScreenStart,
			verb:  names.Last(names.Start) + " …",
		},
		{
			label: func(Fleet) string { return "Agents …" },
			says:  agentsSays,
			show:  func(f Fleet) bool { return f.Read && f.Agents > 0 },
			opens: ScreenAgents,
			verb:  wordOpen,
		},
		{label: func(f Fleet) string { return "Stop " + f.Name }}, // stub: the stand-down's
	}
}

// agentsSays is how many agents f declares, and that they are drawn by team.
func agentsSays(f Fleet) string {
	if f.Agents == 1 {
		return "1"
	}
	return strconv.Itoa(f.Agents) + ", by team"
}

// shownActions is f's overview actions the overview shows, in order.
func shownActions(f Fleet) []action {
	var out []action
	for _, a := range overviewActions() {
		if a.show != nil && a.show(f) {
			out = append(out, a)
		}
	}
	return out
}

// actionRows is f's overview actions as rows, the one at sel selected.
func actionRows(f Fleet, sel int) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for i, a := range shownActions(f) {
		text := a.label(f)
		if a.says != nil {
			text += "   " + a.says(f)
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: i == sel})
	}
	return rows
}
