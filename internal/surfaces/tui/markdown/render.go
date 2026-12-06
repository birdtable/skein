// Package markdown draws the Markdown the terminal app shows, a brief, a role card and a
// run log's text, through glamour at a width, in go-console's theme (#2298). That text
// comes from files skein did not write and from what agents typed, so every control and
// escape sequence is taken out before glamour reads it: a transcript cannot move the
// cursor, clear the screen or set the window's title. Every colour is a role of the
// theme the widgets draw in; none is glamour's own, and code is not highlighted.
package markdown

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	gansi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// Render is text, Markdown from a file skein did not write, drawn in l at width columns:
// its control and escape sequences taken out first, then glamour's rendering in the look's
// theme, with no escape at all in a plain look (NO_COLOR, or no terminal). A rendering
// that fails is the cleaned text as it is, under a line that says it was not rendered and
// why, and the error: never a blank panel (R9).
func Render(l widgets.Look, text string, width int) (string, error) {
	return render(l, text, width, glamour.NewTermRenderer)
}

// newRenderer is glamour's constructor, handed in so a test can make one that fails.
type newRenderer func(...glamour.TermRendererOption) (*glamour.TermRenderer, error)

func render(l widgets.Look, text string, width int, open newRenderer) (string, error) {
	clean := Clean(text)
	r, err := open(glamour.WithStyles(style(l)), glamour.WithWordWrap(width))
	out := ""
	if err == nil {
		out, err = r.Render(clean)
	}
	if err != nil {
		return "not rendered as Markdown, shown as written: " + Clean(err.Error()) + "\n\n" + clean, fmt.Errorf("markdown: %w", err)
	}
	if l.Plain {
		return ansi.Strip(out), nil
	}
	return hyperlink.ReplaceAllString(out, ""), nil
}

// hyperlink is an OSC 8 hyperlink's escape, which glamour puts on a link's address. The
// address is printed beside the link's text, and is not made a hyperlink: it comes from a
// file someone else wrote, and the app draws in cells.
var hyperlink = regexp.MustCompile(`\x1b\]8;[^\x07\x1b]*(?:\x07|\x1b\\)`)

// Clean is text with every escape sequence taken out (CSI, OSC, DCS and the rest, their
// payloads too) and then every control character but a newline and a tab: C0, DEL and C1,
// a carriage return among them, which would let a line overwrite the one before it. The
// Unicode marks that reorder text on screen go as well, so what is drawn reads in the
// order it was written.
func Clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return -1
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, ansi.Strip(text))
}

// style is glamour's ASCII style with the look's colours on it: headings and links in the
// action role, code on the theme's code ground, bold and italics drawn rather than
// marked; a block quote keeps its bar. A plain look is the ASCII style alone, which draws no
// colour and keeps the marks.
func style(l widgets.Look) gansi.StyleConfig {
	s := styles.ASCIIStyleConfig
	if l.Plain {
		return s
	}
	action, ground := colour(l, l.Theme.Action), colour(l, l.Theme.CodeGround)
	yes := true
	s.Heading.Color, s.Heading.Bold = action, &yes
	s.Link.Color, s.LinkText.Color, s.LinkText.Bold = action, action, &yes
	s.Strong.Bold, s.Emph.Italic = &yes, &yes
	s.Strong.BlockPrefix, s.Strong.BlockSuffix, s.Emph.BlockPrefix, s.Emph.BlockSuffix = "", "", "", ""
	s.Code.BackgroundColor = ground
	return s
}

// colour is c's half for the look's ground, nil where the theme leaves the role empty.
func colour(l widgets.Look, c ui.Colour) *string {
	v := c.Light
	if l.Dark {
		v = c.Dark
	}
	if v == "" {
		return nil
	}
	return &v
}
