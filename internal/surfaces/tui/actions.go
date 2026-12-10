package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// An action is one row of a fleet's overview that a person can choose: its
// words, what it does in a few words after them, whether the overview
// shows it for the fleet, and what choosing it does, nil for nothing yet. A
// row is added by one entry in overviewActions.
type action struct {
	label func(f Fleet) string
	says  func(f Fleet) string
	show  func(f Fleet) bool
	do    func(m *Model, f Fleet) tea.Cmd
}

// overviewActions is the overview's actions, in the order they are drawn.
// An entry whose show is nil is a stub, drawn by none yet: Stop is the
// stand-down's (its row and count, frame 6.1).
func overviewActions() []action {
	return []action{
		{
			label: func(f Fleet) string { return "Start " + f.Name },
			show:  func(f Fleet) bool { return f.Read && f.Running == 0 && f.NeedsYou == 0 },
		},
		{
			label: func(f Fleet) string { return "Stop " + f.Name },
			says:  stopSays,
			show:  func(f Fleet) bool { return f.Read && f.Running > 0 },
			do:    func(m *Model, f Fleet) tea.Cmd { return m.stop(f.Name) },
		},
	}
}

// actionRows is f's overview actions as rows, the first selected when sel.
func actionRows(f Fleet, sel bool) []widgets.PanelRow {
	var rows []widgets.PanelRow
	for _, a := range overviewActions() {
		if a.show == nil || !a.show(f) {
			continue
		}
		text := a.label(f)
		if a.says != nil {
			if says := a.says(f); says != "" {
				text += "   " + says
			}
		}
		rows = append(rows, widgets.PanelRow{Text: text, Sel: sel && len(rows) == 0})
	}
	return rows
}

// stopSays is what a stop of f would do, once its R3 readings are read.
func stopSays(f Fleet) string {
	if f.Standing == nil {
		return ""
	}
	return f.Standing.Words()
}

// chosen is what choosing f's selected action does: the first shown is the
// selected one.
func (m *Model) chosen(f Fleet) tea.Cmd {
	for _, a := range overviewActions() {
		if a.show != nil && a.show(f) {
			if a.do == nil {
				return nil
			}
			return a.do(m, f)
		}
	}
	return nil
}
