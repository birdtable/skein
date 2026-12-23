package tui

import (
	"slices"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A WarnSource reads the settings warnings of the roster at file, or why they
// could not be read. It may take long, so the fleets never wait for it.
type WarnSource func(file string) (warnings []string, why string)

// warnRead is one fleet's warnings as read.
type warnRead struct {
	lines []string
	why   string
}

// warnedMsg is one fleet's warnings read, and the fleets still to read.
type warnedMsg struct {
	fleet string
	read  warnRead
	rest  []Fleet
}

// Warning is m reading its fleets' settings warnings through src, a fleet at a
// time, once it has listed them.
func (m *Model) Warning(src WarnSource) *Model {
	m.warnSrc = src
	return m
}

// readWarnings is the command that reads every fleet's warnings again, none
// while a reading is out.
func (m *Model) readWarnings() tea.Cmd {
	if m.warnSrc == nil || m.warning {
		return nil
	}
	var of []Fleet
	for _, f := range m.world.Fleets {
		if f.File != "" {
			of = append(of, f)
		}
	}
	m.warning = len(of) > 0
	return m.warnNext(of)
}

// warnNext reads the first of of's warnings.
func (m *Model) warnNext(of []Fleet) tea.Cmd {
	if len(of) == 0 {
		return nil
	}
	src := m.warnSrc
	return func() tea.Msg {
		lines, why := src(of[0].File)
		return warnedMsg{fleet: of[0].Name, read: warnRead{lines: lines, why: why}, rest: of[1:]}
	}
}

// sawWarnings takes one fleet's warnings and reads the next's.
func (m *Model) sawWarnings(msg warnedMsg) tea.Cmd {
	if m.warns == nil {
		m.warns = map[string]warnRead{}
	}
	m.warns[msg.fleet] = msg.read
	m.keepWarnings()
	m.warning = len(msg.rest) > 0
	return m.warnNext(msg.rest)
}

// keepWarnings puts each fleet's warnings, as last read, in the world, which
// is read without them.
func (m *Model) keepWarnings() {
	for i := range m.world.Fleets {
		f := &m.world.Fleets[i]
		if r, ok := m.warns[f.Name]; ok && f.File != "" {
			f.Warnings, f.WarnWhy = r.lines, r.why
		}
	}
}

// warnsToCome is whether f's warnings are still to be read: until then it is
// never one that has none (R5).
func (m *Model) warnsToCome(f Fleet) bool {
	_, ok := m.warns[f.Name]
	return m.warnSrc != nil && f.File != "" && !ok
}

// leave holds fleet's warnings as seen: its overview named them, and the
// person has moved on. They are seen for as long as the app is open.
func (m *Model) leave(fleet string) {
	f, ok := m.world.find(fleet)
	if !ok || f.WarnWhy != "" || m.warnsToCome(f) {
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
// the reason where they could not be read, or that they are being read.
func (m *Model) warnRows(f Fleet) []widgets.PanelRow {
	if m.warnsToCome(f) {
		return []widgets.PanelRow{{Text: "reading its settings warnings…", Dim: true}}
	}
	if f.WarnWhy != "" {
		return m.wrap("settings warnings unread: "+f.WarnWhy, true)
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
		return []widgets.PanelRow{{Text: count(len(f.Warnings), "warning") + ", seen: skein fleet check lists them", Dim: true}}
	}
	rows := []widgets.PanelRow{{Text: count(len(fresh), "new warning"), Attn: true}}
	for _, w := range fresh[:min(len(fresh), warnShown)] {
		rows = append(rows, m.wrap(w, true)...)
	}
	if n := len(fresh) - warnShown; n > 0 {
		rows = append(rows, widgets.PanelRow{Text: strconv.Itoa(n) + " more: skein fleet check lists them", Dim: true})
	}
	return rows
}
