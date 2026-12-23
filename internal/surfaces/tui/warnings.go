package tui

import tea "charm.land/bubbletea/v2"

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

// sawSettings holds fleet's warnings as seen, once its settings are open, which
// say each in full. They are seen for as long as the app is open.
func (m *Model) sawSettings(fleet string) {
	f, ok := m.world.find(fleet)
	if !ok || f.WarnWhy != "" || m.warnsToCome(f) {
		return
	}
	if m.warned == nil {
		m.warned = map[string][]string{}
	}
	m.warned[fleet] = f.Warnings
}
