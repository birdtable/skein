package tui

// A fleet's settings: whether its files are sound, a row a warning, and one
// warning on its own, with what to write instead where that is known.

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Warning is one thing that a fleet's files have crowded or misplaced. Key is
// what makes it the same warning once its line moved. At is its file and line as
// skein names them, Path and Line where to open it. Now is what is written there,
// Why what is wrong with it, and Fix what to write instead, each "" where there
// is none.
type Warning struct {
	Key, At, Says string
	Path          string
	Line          int
	Now, Why, Fix string
}

// A SettingsRead is a fleet's files as read: Sound says what they declare, and
// Why why they could not be read.
type SettingsRead struct {
	Sound    string
	Warnings []Warning
	Why      string
}

// keys is each warning's key.
func (s SettingsRead) keys() []string {
	var out []string
	for _, w := range s.Warnings {
		out = append(out, w.Key)
	}
	return out
}

// An Editor is a Hand that opens a file in the person's own editor, at a line
// where line is not 0, the app off the screen until they are back.
type Editor interface {
	Edit(ctx context.Context, path string, line int) ExecCommand
}

// editedMsg is the person back from their editor, or why it did not open.
type editedMsg struct{ err error }

// settingsView is the Settings screen: how many warnings were new as it opened,
// the row selected, and the key of the warning on its own, "" for the list, with
// the row selected there.
type settingsView struct {
	fresh, sel int
	one        string
	pick       int
}

// openSettings opens the settings of the fleet on show, whose warnings are seen
// from here on.
func (m *Model) openSettings() {
	f, _ := m.world.find(m.fleet)
	m.setting = settingsView{fresh: m.freshWarnings(f)}
	m.sawSettings(m.fleet)
	m.screen, m.readTop = ScreenSettings, 0
}

// freshWarnings is how many of f's warnings nobody has opened yet.
func (m *Model) freshWarnings(f Fleet) int {
	n := 0
	for _, w := range f.Warnings {
		if !slices.Contains(m.warned[f.Name], w) {
			n++
		}
	}
	return n
}

// oneWarning is the warning on its own, false for the list, or where its
// warning was mended meanwhile.
func (m *Model) oneWarning() (Warning, bool) {
	f, _ := m.world.find(m.fleet)
	at := slices.IndexFunc(f.Settings.Warnings, func(w Warning) bool { return w.Key == m.setting.one })
	if m.screen != ScreenSettings || m.setting.one == "" || at < 0 {
		return Warning{}, false
	}
	return f.Settings.Warnings[at], true
}

// edits is whether this app can open a file in the person's editor.
func (m *Model) edits() bool {
	_, ok := m.hand.(Editor)
	return ok && m.ctx != nil
}

// settingPicks is how many rows of the screen select.
func (m *Model) settingPicks() int {
	if w, ok := m.oneWarning(); ok {
		if m.edits() && w.Path != "" {
			return 2
		}
		return 1
	}
	f, _ := m.world.find(m.fleet)
	n := len(f.Settings.Warnings)
	if m.edits() && f.File != "" {
		n++
	}
	return n
}

// moveSetting moves the selection a row.
func (m *Model) moveSetting(a keys.Action) {
	at := &m.setting.sel
	if _, ok := m.oneWarning(); ok {
		at = &m.setting.pick
	}
	*at = keys.Selection{Row: *at}.Move(a, m.settingPicks(), 1).Row
}

// openSetting is ↵: a warning on its own, a file in the editor, or back.
func (m *Model) openSetting() tea.Cmd {
	f, _ := m.world.find(m.fleet)
	if w, ok := m.oneWarning(); ok {
		if m.setting.pick == 0 && m.settingPicks() == 2 {
			return m.edit(w.Path, w.Line)
		}
		m.setting.one = ""
		return nil
	}
	switch at := m.setting.sel; {
	case at < len(f.Settings.Warnings):
		m.setting.one, m.setting.pick = f.Settings.Warnings[at].Key, 0
	case at < m.settingPicks():
		return m.edit(f.File, 0)
	}
	return nil
}

// edit opens path in the person's editor.
func (m *Model) edit(path string, line int) tea.Cmd {
	in, ok := m.hand.(Editor)
	if !ok {
		return nil
	}
	m.err = ""
	return tea.Exec(in.Edit(m.ctx, path, line), func(err error) tea.Msg { return editedMsg{err} })
}

// edited takes the person back from their editor, and reads the files again.
func (m *Model) edited(msg editedMsg) tea.Cmd {
	if msg.err != nil {
		m.err = msg.err.Error()
	}
	return m.readWarnings()
}

// settingsTitle is the screen's title: the warning's place after it, where one is
// on its own.
func (m *Model) settingsTitle() string {
	if w, ok := m.oneWarning(); ok {
		return "Settings › " + w.At
	}
	return "Settings"
}

// settingsRows is the screen's rows.
func (m *Model) settingsRows() []widgets.PanelRow {
	f, _ := m.world.find(m.fleet)
	if w, ok := m.oneWarning(); ok {
		return m.warningRows(w)
	}
	rows := []widgets.PanelRow{{}}
	switch {
	case m.warnsToCome(f):
		return append(rows, widgets.PanelRow{Text: "reading its settings warnings…", Dim: true, Says: true})
	case f.WarnWhy != "":
		rows = append(rows, m.says("settings warnings unread: "+f.WarnWhy, false)...)
	case f.Settings.Sound != "":
		rows = append(rows, m.says(f.Settings.Sound, false)...)
	}
	rows = append(rows, widgets.PanelRow{})
	sel := min(m.setting.sel, m.settingPicks()-1)
	if n := len(f.Settings.Warnings); n > 0 {
		head := many(n, "warning") + ", seen"
		if m.setting.fresh > 0 {
			head = many(n, "warning") + ", " + strconv.Itoa(min(m.setting.fresh, n)) + " new"
		}
		rows = append(rows, widgets.PanelRow{Text: head, Head: true})
		width := 0
		for _, w := range f.Settings.Warnings {
			width = max(width, ansi.StringWidth(w.At))
		}
		for i, w := range f.Settings.Warnings {
			rows = append(rows, widgets.PanelRow{Text: padTo(w.At, min(width, warnAt)) + "    " + w.Says, Sel: i == sel})
		}
		rows = append(rows, widgets.PanelRow{})
	} else if f.WarnWhy == "" {
		rows = append(rows, m.says(settingsFile(f)+" has no warnings.", false)...)
		rows = append(rows, widgets.PanelRow{})
	}
	if m.edits() && f.File != "" {
		rows = append(rows, widgets.PanelRow{Text: padTo("Open "+settingsFile(f)+" …", warnAt) + "    in your editor", Sel: sel == len(f.Settings.Warnings)})
	}
	return rows
}

// warnAt is the most room a warning's place takes before its words.
const warnAt = 26

// warningRows is one warning on its own: what is written, why that is wrong, and
// what to write instead.
func (m *Model) warningRows(w Warning) []widgets.PanelRow {
	var parts [][]widgets.PanelRow
	if w.Now != "" {
		parts = append(parts, m.says(w.Now, false))
	}
	parts = append(parts, m.says(w.Why, false))
	if w.Fix != "" {
		var fix []widgets.PanelRow
		for l := range strings.Lines(w.Fix) {
			fix = append(fix, widgets.PanelRow{Text: strings.TrimRight(l, "\n")})
		}
		parts = append(parts, fix)
	}
	rows := append([]widgets.PanelRow{{}}, spaced(parts...)...)
	leave := 0
	if m.settingPicks() == 2 {
		text := "Open " + filepath.Base(w.Path)
		if w.Line > 0 {
			text += " at line " + strconv.Itoa(w.Line)
		}
		rows, leave = append(rows, widgets.PanelRow{Text: text, Sel: m.setting.pick == 0}), 1
	}
	return append(rows, widgets.PanelRow{Text: "Leave it", Sel: min(m.setting.pick, leave) == leave})
}

// settingVerb is the key bar's word for ↵, "" where no row selects.
func (m *Model) settingVerb() string {
	_, one := m.oneWarning()
	switch n := m.settingPicks(); {
	case n == 0:
		return ""
	case one && m.setting.pick >= n-1:
		return wordLeave
	}
	return wordOpen
}
