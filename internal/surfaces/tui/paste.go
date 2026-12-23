package tui

import "strings"

// paste puts pasted text where the screen on show takes text: Find, the start
// screen's filter, the note to an agent or the new fleet's folder. Anywhere else, the count typed to
// stop the Engine among them, it does nothing.
func (m *Model) paste(text string) {
	text = pasted(text)
	switch {
	case m.help || text == "":
	case m.finding:
		m.query, m.hit = m.query+text, 0
	case m.screen == ScreenStart:
		m.setFilter(m.filter + text)
	case m.screen == ScreenAgent && m.one.typing:
		m.one.text += text
	default:
		m.typeFolder(text)
	}
}

// pasted is the text of a paste, up to its first line end or control
// character. A Windows console can put a NUL before each character typed with
// shift, a path's colon among them: those are dropped, and end nothing.
func pasted(text string) string {
	text = strings.ReplaceAll(text, "\x00", "")
	if at := strings.IndexFunc(text, func(r rune) bool { return r < ' ' }); at >= 0 {
		text = text[:at]
	}
	return text
}
