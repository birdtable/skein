package widgets

import "github.com/birdtable/go-console/ui"

// Chip is a short word in brackets, the word in its tone: a state, a kind, a mark. The
// brackets stay in a plain look, so a chip still reads as one there.
func Chip(l Look, tone ui.Tone, word string) string {
	m := l.style(ui.ToneMuted)
	return l.out(m.Render("[") + l.style(tone).Render(word) + m.Render("]"))
}
