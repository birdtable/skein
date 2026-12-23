package tui

// What else Fleets offers under its fleets: this computer, and every command
// skein has when it is typed.

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Computer is what Fleets says of the machine, each part in the words it is
// drawn in: "" was not looked at, and one that could not be read says unread
// (R5).
type Computer struct {
	Claude   string // Claude Code's version, looked at where there is no fleet yet
	Accounts string // how many accounts the switcher holds
	Account  string // the one in use, and how much of its week is used
	Disk     string // the free space
}

// A Command is one row of Every command: a command as it is typed after skein,
// and what it does. One that does nothing by itself heads those after it.
type Command struct{ Name, Does string }

// commandsTitle is the screen that lists every command.
const commandsTitle = "Every command"

// macEngine is the Engine's row on This computer.
const macEngine = "Engine"

// openMacPage opens This computer on the page of its row name, which is drawn
// once the rows are read.
func (m *Model) openMacPage(name string) tea.Cmd {
	cmd := m.openMac()
	m.macSel, m.macPage, m.macTop, m.macPick = name, name, 0, ""
	return tea.Batch(cmd, m.readSlow())
}

// The rows of Something else.
const (
	elseComputer = macTitle + " …"
	elseCommands = commandsTitle + " …"
)

// An elseRow is one row of Something else: its name and what is said beside it.
type elseRow struct{ name, says string }

// Listing is m offering every command of cs.
func (m *Model) Listing(cs []Command) *Model {
	m.commands = cs
	return m
}

// elseRows is what else there is. None is offered while the Engine's start is
// what Fleets is about, nor before the fleets were read.
func (m *Model) elseRows() []elseRow {
	w := m.world
	read := len(w.Fleets) > 0 || w.Counted || w.Unread != "" || m.src == nil
	if !read || m.engineRow() == 1 || m.engine.told != "" || m.engine.doing {
		return nil
	}
	rows := []elseRow{{elseComputer, w.computerLine()}}
	if len(m.commands) > 0 {
		says := ""
		if m.fresh() {
			says = "what skein does when typed"
		}
		rows = append(rows, elseRow{elseCommands, says})
	}
	return rows
}

// elsePanel is elseRows under their head, drawn.
func (m *Model) elsePanel() []widgets.PanelRow {
	rows := m.elseRows()
	if len(rows) == 0 {
		return nil
	}
	out := []widgets.PanelRow{{Text: "Something else", Head: true}}
	for _, r := range rows {
		out = append(out, widgets.PanelRow{Text: strings.TrimRight(padTo(r.name, ansi.StringWidth(elseComputer))+"   "+r.says, " "), Sel: m.onElse(r.name)})
	}
	return out
}

// onElse is whether the row of Something else called name is selected.
func (m *Model) onElse(name string) bool {
	ps := m.picks()
	return m.screen == ScreenFleets && m.sel < len(ps) && ps[m.sel].at == name
}

// onCommands is whether Every command is selected.
func (m *Model) onCommands() bool { return m.onElse(elseCommands) }

// computerLine is the machine in one row: the Engine, the account in use and the
// disk, and where there is no fleet yet, Claude Code and the accounts instead.
func (w World) computerLine() string {
	parts := []string{w.engineSays(), w.Computer.Account, w.Computer.Disk}
	if len(w.Fleets) == 0 {
		parts = []string{w.Computer.Claude, w.Computer.Accounts, w.Computer.Disk}
	}
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// engineSays is the Engine's state in the machine's row.
func (w World) engineSays() string {
	switch w.Engine {
	case EngineUp:
		return "Engine up"
	case EngineNeverRan:
		return "Engine not started"
	case EngineDown:
		if w.atRest() {
			return "Engine at rest"
		}
		return "Engine not running"
	case EngineOther:
		return "Engine: another version"
	case EngineUnread:
	}
	return "Engine " + wordUnread
}

// commandRows is Every command, from the first row not scrolled past.
func (m *Model) commandRows() []widgets.PanelRow {
	width := 0
	for _, c := range m.commands {
		if c.Does != "" {
			width = max(width, ansi.StringWidth(c.Name))
		}
	}
	rows := make([]widgets.PanelRow, 0, len(m.commands))
	for _, c := range m.commands[min(m.commandsTop, len(m.commands)):] {
		if c.Does == "" {
			rows = append(rows, widgets.PanelRow{Text: c.Name, Head: true})
			continue
		}
		rows = append(rows, widgets.PanelRow{Text: padTo(c.Name, width) + "   " + c.Does})
	}
	return rows
}

// moveCommands scrolls Every command by a row, held at either end.
func (m *Model) moveCommands(a keys.Action) {
	last := max(len(m.commands)-(m.height-frameRows), 0)
	if a == keys.Down {
		m.commandsTop = min(m.commandsTop+1, last)
	} else {
		m.commandsTop = min(max(m.commandsTop-1, 0), last)
	}
}
