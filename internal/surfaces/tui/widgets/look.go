// Package widgets draws the terminal app's parts, the names the page draws in boxes, in
// cells: a table, a gauge, a sparkline, a chip, a strip and tabs. Each is a function from
// data to a string, so a golden holds it, and a command that wants one calls the function
// and imports no Charm package itself. Every colour is a role of go-console's theme; no
// widget names a colour of its own.
package widgets

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// A Look is what a widget is drawn in: go-console's theme, the half of it for the
// terminal's ground, and whether colour is drawn at all.
type Look struct {
	Theme ui.Theme
	Dark  bool // the terminal's ground is dark: each role's Dark half is drawn
	Plain bool // no escape at all: NO_COLOR is set, or the stream is not a terminal
	// Mark is the mark's two colours on each ground, the pair's then the lead's:
	// the banner's own (ui.Wordmark), handed in. Nil draws the mark in the text's colour.
	Mark *ui.Gradient
}

// LookFor is the look for a terminal, plain where NO_COLOR is set to anything.
func LookFor(getenv func(string) string, theme ui.Theme, dark bool) Look {
	return Look{Theme: theme, Dark: dark, Plain: getenv("NO_COLOR") != ""}
}

// colour is a tone's colour in the look's theme, or none: the tone's role left empty, or
// a tone no role paints.
func (l Look) colour(t ui.Tone) color.Color {
	var c ui.Colour
	switch t {
	case ui.ToneGood:
		c = l.Theme.Good
	case ui.ToneAttn:
		c = l.Theme.Attn
	case ui.ToneBad:
		c = l.Theme.Bad
	case ui.ToneAction:
		c = l.Theme.Action
	case ui.ToneMuted:
		c = l.Theme.Muted
	case ui.TonePlain, ui.ToneStrong:
	}
	v := c.Light
	if l.Dark {
		v = c.Dark
	}
	if v == "" {
		return nil
	}
	return lipgloss.Color(v)
}

// style is a tone as a lipgloss style: its colour, bold for the strong tone, and faint for
// the muted one where the theme gives it no colour, as go-console draws it.
func (l Look) style(t ui.Tone) lipgloss.Style {
	s := lipgloss.NewStyle()
	if c := l.colour(t); c != nil {
		s = s.Foreground(c)
	}
	switch t {
	case ui.ToneStrong:
		s = s.Bold(true)
	case ui.ToneMuted:
		if l.colour(t) == nil {
			s = s.Faint(true)
		}
	case ui.TonePlain, ui.ToneGood, ui.ToneAttn, ui.ToneBad, ui.ToneAction:
	}
	return s
}

// out is what a widget hands back: as drawn, or with every escape taken out for a plain look.
func (l Look) out(s string) string {
	if l.Plain {
		return ansi.Strip(s)
	}
	return s
}
