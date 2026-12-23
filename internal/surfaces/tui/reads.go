package tui

// The two screens a fleet's overview opens to be read: its settings warnings,
// and its run log.

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/markdown"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A LogSource is the lines of fleet's run log of today, or why they could not
// be read.
type LogSource func(ctx context.Context, fleet string) (lines []string, why string)

// runLogRead is a fleet's run log, once read.
type runLogRead struct {
	fleet string
	read  bool
	lines []string
	why   string
}

// runLogMsg is a run log read.
type runLogMsg runLogRead

// Logging is m reading a fleet's run log through src, under the context Reading
// gave.
func (m *Model) Logging(src LogSource) *Model {
	m.logSrc = src
	return m
}

// reads is whether the screen on show is one of these two.
func (m *Model) reads() bool { return m.screen == ScreenSettings || m.screen == ScreenRunLog }

// openSettings opens the settings of the fleet on show, whose warnings are seen
// from here on.
func (m *Model) openSettings() {
	m.sawSettings(m.fleet)
	m.screen, m.readTop = ScreenSettings, 0
}

// openRunLog opens the run log of the fleet on show and reads it.
func (m *Model) openRunLog() tea.Cmd {
	m.screen, m.readTop, m.runLog = ScreenRunLog, 0, runLogRead{fleet: m.fleet}
	src, parent, fleet := m.logSrc, m.ctx, m.fleet
	if src == nil || parent == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, readFor)
		defer cancel()
		lines, why := src(ctx, fleet)
		return runLogMsg{fleet: fleet, read: true, lines: lines, why: why}
	}
}

// seeRunLog takes a run log read, and shows its end, where its newest lines are.
func (m *Model) seeRunLog(msg runLogMsg) {
	if m.screen != ScreenRunLog || msg.fleet != m.fleet {
		return
	}
	m.runLog = runLogRead(msg)
	m.readTop = m.readLast()
}

// readPanel is the title and the rows of the screen on show, from the first not
// scrolled past.
func (m *Model) readPanel() (string, []widgets.PanelRow) {
	title := "Settings"
	if m.screen == ScreenRunLog {
		title = "Run log"
	}
	rows := m.linesToRead()
	return title, rows[min(m.readTop, m.readLast()):]
}

// linesToRead is every row of the screen on show.
func (m *Model) linesToRead() []widgets.PanelRow {
	if m.screen == ScreenRunLog {
		return m.runLogRows()
	}
	f, _ := m.world.find(m.fleet)
	switch {
	case m.warnsToCome(f):
		return []widgets.PanelRow{{}, {Text: "reading its settings warnings…", Dim: true}}
	case f.WarnWhy != "":
		return append([]widgets.PanelRow{{}}, m.wrap("settings warnings unread: "+f.WarnWhy, false)...)
	case len(f.Warnings) == 0:
		return []widgets.PanelRow{{}, {Text: settingsFile(f) + " has no warnings."}}
	}
	rows := []widgets.PanelRow{{}, {Text: many(len(f.Warnings), "warning"), Head: true}}
	for _, w := range f.Warnings {
		rows = append(rows, m.wrap(w, false)...)
	}
	return rows
}

// runLogRows is the run log's rows.
func (m *Model) runLogRows() []widgets.PanelRow {
	switch l := m.runLog; {
	case !l.read:
		return []widgets.PanelRow{{}, {Text: "reading it…", Dim: true}}
	case l.why != "" && len(l.lines) == 0:
		return slices.Concat([]widgets.PanelRow{{}}, m.wrap("The run log is unread: "+l.why, false), m.eachRows())
	case len(l.lines) == 0:
		return append([]widgets.PanelRow{{}, {Text: "Nothing is written in it today."}}, m.eachRows()...)
	}
	var rows []widgets.PanelRow
	if m.runLog.why != "" {
		rows = append(m.wrap("Part of it is unread: "+m.runLog.why, true), widgets.PanelRow{})
	}
	for _, l := range m.runLog.lines {
		rows = append(rows, m.wrap(markdown.Clean(l), false)...)
	}
	return append(rows, m.eachRows()...)
}

// eachRows is what happened in the fleet since the person last looked, each by
// name, after its log.
func (m *Model) eachRows() []widgets.PanelRow {
	if m.since.Fleet != m.fleet {
		return nil
	}
	var rows []widgets.PanelRow
	for i, l := range m.since.each() {
		if i == 0 {
			rows = []widgets.PanelRow{{}, {Text: l, Head: true}}
			continue
		}
		rows = append(rows, m.wrap(l, false)...)
	}
	return rows
}

// readLast is how many rows are scrolled past at the end.
func (m *Model) readLast() int { return max(len(m.linesToRead())-(m.height-frameRows), 0) }

// moveRead scrolls the screen on show by a row, held at either end.
func (m *Model) moveRead(a keys.Action) {
	if a == keys.Down {
		m.readTop = min(m.readTop+1, m.readLast())
	} else {
		m.readTop = max(min(m.readTop, m.readLast())-1, 0)
	}
}

// readTyped is the command of the screen on show: "" for the run log, which no
// command prints.
func (m *Model) readTyped() string {
	if m.screen == ScreenRunLog {
		return ""
	}
	line := names.Tool + " " + names.Check
	if f, ok := m.world.find(m.fleet); ok && !f.Here {
		line += " --fleet " + f.Name
	}
	return line
}

// settingsFile is the name of f's roster file.
func settingsFile(f Fleet) string {
	if f.File == "" {
		return rosterFile
	}
	return cmp.Or(filepath.Base(f.File), rosterFile)
}

// rosterFile is what a fleet's roster is called.
const rosterFile = "skein.toml"

// settingsSays is what the Settings row says of f: its file, and how many
// warnings it has, those new since its settings were last open told apart. One
// whose warnings are not read is never one that has none (R5).
func (m *Model) settingsSays(f Fleet) string {
	says := settingsFile(f)
	seen, opened := m.warned[f.Name]
	fresh := 0
	for _, w := range f.Warnings {
		if !slices.Contains(seen, w) {
			fresh++
		}
	}
	switch {
	case m.warnsToCome(f):
		return says + " · reading its warnings…"
	case f.WarnWhy != "":
		return says + " · warnings unread"
	case len(f.Warnings) == 0:
		return says
	case !opened:
		return says + " · " + many(len(f.Warnings), "warning")
	case fresh > 0:
		return says + " · " + many(fresh, "new warning")
	}
	return says + " · " + many(len(f.Warnings), "warning") + ", seen"
}

// many is n of word: "1 warning", "2 warnings".
func many(n int, word string) string { return strconv.Itoa(n) + " " + plural(n, word) }
