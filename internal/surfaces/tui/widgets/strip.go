package widgets

import (
	"strings"

	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// A Fact is one part of a strip: a label, muted, and its value in its tone.
type Fact struct {
	Label, Value string
	Tone         ui.Tone
}

// Strip is facts on one line, " · " between them, cut with an ellipsis at width.
func Strip(l Look, facts []Fact, width int) string {
	parts := make([]string, 0, len(facts))
	for _, f := range facts {
		v := l.style(f.Tone).Render(f.Value)
		if f.Label != "" {
			v = l.style(ui.ToneMuted).Render(f.Label) + " " + v
		}
		parts = append(parts, v)
	}
	return l.out(ansi.Truncate(strings.Join(parts, l.style(ui.ToneMuted).Render(" · ")), width, "…"))
}

// Tabs is a row of names, the one at index at in brackets and strong, the rest muted, cut
// with an ellipsis at width. The brackets mark it in a plain look too.
func Tabs(l Look, names []string, at, width int) string {
	parts := make([]string, 0, len(names))
	for i, n := range names {
		if i == at {
			parts = append(parts, l.style(ui.ToneStrong).Render("["+n+"]"))
			continue
		}
		parts = append(parts, l.style(ui.ToneMuted).Render(" "+n+" "))
	}
	return l.out(ansi.Truncate(strings.Join(parts, " "), width, "…"))
}
