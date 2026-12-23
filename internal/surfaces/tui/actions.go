package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// An action is one row of a fleet's overview that a person can choose: its
// words, what it does in a few words after them, whether the overview shows
// it for the fleet, the screen ↵ opens, and the verb the key bar gives ↵ on it,
// ending in … where that screen asks more first. One that reads and changes
// nothing is apart from those that start and stop. A row is added by one entry
// in overviewActions.
type action struct {
	label func(f Fleet) string
	says  func(m *Model, f Fleet) string
	show  func(f Fleet) bool
	opens Screen
	verb  string
	reads bool
	stops bool // ↵ stops the fleet: it opens no screen
}

// overviewActions is the overview's actions, in the order they are drawn.
// The whole fleet's start is the overview's first row (fleetStart).
func overviewActions() []action {
	return []action{
		{
			label: func(Fleet) string { return "Start one agent …" },
			show:  func(f Fleet) bool { return f.Read && f.Agents > 1 && f.Agents > f.Running },
			opens: ScreenStart,
			verb:  names.Last(names.Start) + " …",
		},
		{
			label: func(f Fleet) string { return "Stop " + f.Name },
			says:  (*Model).stopSays,
			show:  func(f Fleet) bool { return f.Read && f.Running > 0 && f.Keeps != KeepsStopped },
			verb:  names.Last(names.Down),
			stops: true,
		},
		{
			label: func(Fleet) string { return "Agents …" },
			says:  func(_ *Model, f Fleet) string { return agentsSays(f) },
			show:  func(f Fleet) bool { return f.Read && f.Agents > 0 && f.others() == 0 },
			opens: ScreenAgents,
			verb:  wordOpen,
			reads: true,
		},
		{
			label: func(Fleet) string { return "Settings …" },
			says:  (*Model).settingsSays,
			show:  func(f Fleet) bool { return (f.Read || f.File != "") && (f.Keeps != KeepsStopped || f.idle()) },
			opens: ScreenSettings,
			verb:  wordOpen,
			reads: true,
		},
		{
			label: func(Fleet) string { return "Run log …" },
			says:  func(*Model, Fleet) string { return "today's" },
			show:  func(f Fleet) bool { return f.idle() && f.Log },
			opens: ScreenRunLog,
			verb:  wordOpen,
			reads: true,
		},
	}
}

// agentsSays is how many agents f declares, and that they are drawn by team.
func agentsSays(f Fleet) string {
	if f.Agents == 1 {
		return "1 · add more"
	}
	return strconv.Itoa(f.Agents) + ", by team"
}

// actionsOf is f's overview actions as its overview shows them now: only those
// that start or stop while how its start ended is said, and none where an agent
// failed to start, whose own rows come first.
func (m *Model) actionsOf(f Fleet) []action {
	all := shownActions(f)
	end := m.endOn(f)
	if end == nil {
		return all
	}
	if len(end.failed(f)) > 0 {
		return nil
	}
	return slices.DeleteFunc(all, func(a action) bool { return a.reads })
}

// shownActions is f's overview actions the overview shows, in order.
func shownActions(f Fleet) []action {
	var out []action
	for _, a := range overviewActions() {
		if a.show(f) {
			out = append(out, a)
		}
	}
	return out
}

// saysAt is where what is said of an action starts, counted from its label.
const saysAt = 18

// actionRows is f's overview actions as rows, sel saying which is selected, a
// blank row before those that only read where nothing runs.
func (m *Model) actionRows(f Fleet, sel func(action) bool, width int) []widgets.PanelRow {
	var rows []widgets.PanelRow
	apart := false
	for i, a := range m.actionsOf(f) {
		if a.reads && f.others() == 0 && !apart {
			if apart = true; i > 0 {
				rows = append(rows, widgets.PanelRow{})
			}
		}
		text := a.label(f)
		if a.says != nil {
			text = strings.TrimRight(padTo(text, max(saysAt, width))+a.says(m, f), " ")
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: sel(a)})
	}
	return rows
}
