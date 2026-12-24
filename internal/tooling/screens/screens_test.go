package screens

import (
	"strings"
	"testing"
)

// Each colour Rook paints for a dark terminal is drawn in its light half,
// faint is dim, bold is bold, and a name is escaped.
//
// What it costs when this fails: the README shows cyan on white at 1.6:1, or
// a session called <b> breaks the picture.
func TestAPictureIsDrawnInTheLightHalfOfEachColour(t *testing.T) {
	out := "\x1b[38;2;34;211;238mskein\x1b[m \x1b[2mnote\x1b[m \x1b[1;38;2;248;113;113mbad\x1b[m <b>&\n" +
		"\x1b[38;2;34;211;238m█▀▄\x1b[m   \n\n"
	svg := string(SVG("skein <x>", out))
	for _, want := range []string{
		`fill="#0e7490">skein</text>`,
		`fill="#6b7078">note</text>`,
		`fill="#b91c1c" font-weight="700">bad</text>`,
		`fill="#1e1e1e">&lt;b&gt;&amp;</text>`,
		`aria-label="skein &lt;x&gt;"`,
		`height="21.30" fill="#0e7490"/>`,
		`height="10.80" fill="#0e7490"/>`,
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("the picture lacks %s:\n%s", want, svg)
		}
	}
	for _, never := range []string{"\x1b", "#22d3ee", "#f87171", "<b>"} {
		if strings.Contains(svg, never) {
			t.Errorf("the picture holds %q:\n%s", never, svg)
		}
	}
	if n := strings.Count(svg, ` y="`); n == 0 {
		t.Fatal("nothing was drawn")
	}
}

// The blank lines a command opens and ends on are not drawn, nor the spaces
// at a line's end, so the window is as big as what was printed.
func TestAPictureIsAsBigAsWhatWasPrinted(t *testing.T) {
	a := string(SVG("skein", "\n\nok\n\n"))
	b := string(SVG("skein", "ok      "))
	if a != b {
		t.Errorf("blank lines or trailing spaces changed the picture:\n%s\n%s", a, b)
	}
}

// A braille cell is drawn as its dots, each where Unicode numbers it, and
// not as a glyph a font may draw at any size or not at all.
//
// What it costs when this fails: the README's banner shows skein's mark as
// whatever the reader's font has for U+28xx, or as boxes.
func TestBrailleIsDrawnAsItsDots(t *testing.T) {
	svg := string(SVG("skein", "\x1b[38;2;34;211;238m⡇\x1b[m\n")) // dots 1, 2, 3 and 7: the left column
	if n := strings.Count(svg, `<circle cx="24.11"`); n != 4 {
		t.Errorf("%d dots in the left column, not 4:\n%s", n, svg)
	}
	if strings.Contains(svg, "⡇") || strings.Count(svg, `fill="#0e7490"/>`) != 4 {
		t.Errorf("the cell was not drawn as four dots in its light colour:\n%s", svg)
	}
}

// A screen of the app is drawn on the ground it was painted for: on a dark one in
// the colours it has, its words light and its faint ones dimmer, and a key's cap,
// which swaps its colours, in the ground's own on the words'.
//
// What it costs when this fails: a reader on a dark page has a white window with
// words they can't read, or keys with no caps.
func TestAScreenOfTheAppIsDrawnOnItsGround(t *testing.T) {
	t.Parallel()
	frame := "\x1b[38;2;34;211;238mhub\x1b[m \x1b[2mnote\x1b[m word \x1b[7m q \x1b[27m quit"
	dark := string(onDark().window("skein", parse(frame, onDark().colours)))
	for _, want := range []string{
		`rx="10" fill="#1e1e1e"`, `fill="#22d3ee">hub</text>`, `fill="#8b9099">note</text>`, `fill="#d4d4d4">word</text>`,
		`height="21.00" fill="#d4d4d4"/>`, `fill="#1e1e1e">q</text>`, `fill="#d4d4d4">quit</text>`,
	} {
		if !strings.Contains(dark, want) {
			t.Errorf("the dark picture lacks %s:\n%s", want, dark)
		}
	}
	if pale := string(onLight().window("skein", parse(frame, onLight().colours))); !strings.Contains(pale, `fill="#ffffff">q</text>`) || !strings.Contains(pale, `height="21.00" fill="#1e1e1e"/>`) {
		t.Errorf("the light picture's key has no cap:\n%s", pale)
	}
}
