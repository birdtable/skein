package tui

import (
	"strings"

	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// View is the frame: the app's name on the first line, the error line or the
// keys on the last (from the keymap), and the screen's body between, filling the terminal.
// Nothing is drawn before the terminal says its size.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	if line := tooSmall(m.width, m.height); line != "" {
		return line
	}
	top := widgets.Strip(m.look, []widgets.Fact{{Value: "skein", Tone: ui.ToneStrong}}, m.width)
	foot := widgets.Strip(m.look, footFacts(m.scopes()), m.width)
	if m.err != "" {
		foot = widgets.Strip(m.look, []widgets.Fact{{Value: m.err, Tone: ui.ToneBad}}, m.width)
	}
	if m.height == 1 {
		return foot
	}
	body := make([]string, max(m.height-2, 0))
	switch {
	case m.help:
		copy(body, helpLines(m.look, m.scopes(), m.width))
	case len(m.rows) > 0:
		copy(body, strings.Split(board(m.look, m.rows, m.sel, m.width), "\n"))
	}
	return strings.Join(append(append([]string{top}, body...), foot), "\n")
}
