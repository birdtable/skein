package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/go-console/ui"
)

// G-129: no banner for a screen reader. Under ACCESSIBLE a terminal that
// paints is drawn no mark and no block letters, which a screen reader reads
// a cell at a time; the caller prints its plain heading. Without it, the
// banner is drawn.
//
// What it costs when this fails: a person on a screen reader hears
// forty-odd braille and block cells before every command's first line.
func TestNoBannerForAScreenReader(t *testing.T) { //nolint:paralleltest // swaps the session (useConsole), so serial
	for _, accessible := range []bool{true, false} {
		var out strings.Builder
		useConsole(t, NewConsole(ui.On(ui.Terminal{Colour: true, Width: 96, Unicode: true, Accessible: accessible}), ui.Out(&out)))
		drew := Arrive("dev")
		if braille := strings.ContainsAny(out.String(), glyph+"█"); drew != !accessible || braille != !accessible {
			t.Errorf("accessible %v: drew %v, printed %q", accessible, drew, out.String())
		}
	}
}

// The hello banner is the block letters alone: the tagline beside them and
// the glyph before the version, and no mark of geese to their left.
//
// What it costs when this fails: the banner the README shows and the one a
// person's terminal draws are two different marks.
func TestTheBannerIsTheLettersTheTaglineAndTheGlyph(t *testing.T) { //nolint:paralleltest // swaps the session (useConsole), so serial
	var out strings.Builder
	useConsole(t, NewConsole(ui.On(ui.Terminal{Colour: true, Width: 96, Unicode: true}), ui.Out(&out)))
	if !Arrive("v0.4.0") {
		t.Fatal("no banner at a 96-cell terminal")
	}
	got := out.String()
	for _, want := range []string{"█", tagline, glyph + " v0.4.0"} {
		if !strings.Contains(got, want) {
			t.Errorf("the banner has no %q:\n%s", want, got)
		}
	}
	if strings.ContainsAny(got, "⠢⠊⡨⡀⠔") {
		t.Errorf("the banner still draws the geese:\n%s", got)
	}
}

// A command that keeps running opens with one line: the glyph, skein, the
// version and where. A screen reader gets no glyph, and a pipe or --json
// nothing at all.
//
// What it costs when this fails: the view's address is lost under a banner,
// or a program reading the view's output reads a decoration first.
func TestTheRunningLine(t *testing.T) { //nolint:paralleltest // swaps the session (useConsole) and the build, so serial
	was := thisBuild
	t.Cleanup(func() { thisBuild = was })
	SetBuild("v0.4.0", "abc1234")
	for _, c := range []struct {
		name string
		term ui.Terminal
		want string
	}{
		{"a terminal", ui.Terminal{Interactive: true, Unicode: true, Width: 96}, glyph + " skein v0.4.0   http://127.0.0.1:7420/\n"},
		{"a screen reader", ui.Terminal{Interactive: true, Unicode: true, Accessible: true}, "skein v0.4.0   http://127.0.0.1:7420/\n"},
		{"no Unicode", ui.Terminal{Interactive: true}, "skein v0.4.0   http://127.0.0.1:7420/\n"},
		{"a pipe", ui.Terminal{Unicode: true}, ""},
	} {
		var out strings.Builder
		useConsole(t, NewConsole(ui.On(c.term), ui.Out(&out)))
		runningLine("http://127.0.0.1:7420/")
		if out.String() != c.want {
			t.Errorf("%s: printed %q, want %q", c.name, out.String(), c.want)
		}
	}
}

// A bare skein on a terminal gives the version once, under a banner that can
// be read: where the terminal has no Unicode there is no banner, and where one
// is drawn the app's running line stays away.
//
// What it costs when this fails: quitting the app leaves a banner of quotes
// and underscores, or the version twice.
func TestTheVersionIsSaidOnce(t *testing.T) { //nolint:paralleltest // swaps the session (useConsole), so serial
	was := thisBuild
	t.Cleanup(func() { thisBuild = was })
	SetBuild("v0.4.0", "abc1234")
	for _, unicode := range []bool{true, false} {
		var out strings.Builder
		useConsole(t, NewConsole(ui.On(ui.Terminal{Interactive: true, Colour: true, Width: 96, Unicode: unicode}), ui.Out(&out)))
		drew := Arrive("v0.4.0")
		opening(0)
		if got := out.String(); drew != unicode || strings.Count(got, "v0.4.0") != 1 || strings.ContainsAny(got, `#"`) {
			t.Errorf("unicode %v: drew %v, printed %q", unicode, drew, got)
		}
	}
}

// The block letters shade from teal to indigo, left to right, on a terminal
// of 256 colours or more: one pair of stops on a dark ground, another on a
// light one. Sixteen colours draw them in the action colour, teal, all of a
// piece. With no colour (NO_COLOR, or no terminal) and for a screen reader
// there is no banner at all, so nothing is painted.
//
// What it costs when this fails: the mark the operator chose is drawn in the
// wrong colours, or a terminal that cannot blend gets bands of stray colour.
func TestTheBannerShadesByTheTerminal(t *testing.T) { //nolint:paralleltest // swaps the session (useConsole), so serial
	for _, c := range []struct {
		name       string
		term       ui.Terminal
		want, deny []string
		drew       bool
	}{
		{"dark", ui.Terminal{Colour: true, ColourBits: 24, Dark: true}, []string{"38;2;34;211;238m▄", "38;2;129;140;248m"}, nil, true},
		{"light", ui.Terminal{Colour: true, ColourBits: 24}, []string{"38;2;14;116;144m▄", "38;2;79;70;229m"}, nil, true},
		{"256 colours", ui.Terminal{Colour: true, ColourBits: 8, Dark: true}, []string{"38;5;"}, nil, true},
		{"16 colours", ui.Terminal{Colour: true, ColourBits: 4, Dark: true}, []string{"m▄▀▀ █▄▀ █▀▀ ▀█▀ █▄ █\x1b[m"}, []string{"38;5;", "129;140;248"}, true},
		{"NO_COLOR", ui.Terminal{Interactive: true}, nil, []string{"\x1b["}, false},
		{"no terminal", ui.Terminal{}, nil, []string{"\x1b["}, false},
		{"a screen reader", ui.Terminal{Colour: true, ColourBits: 24, Dark: true, Accessible: true}, nil, []string{"\x1b[", "█"}, false},
	} {
		c.term.Width, c.term.Unicode = 96, true
		var out strings.Builder
		useConsole(t, NewConsole(ui.On(c.term), ui.Out(&out)))
		drew := Arrive("v0.4.0")
		got := out.String()
		if drew != c.drew {
			t.Errorf("%s: drew %v, want %v", c.name, drew, c.drew)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %q in %q", c.name, w, got)
			}
		}
		for _, d := range c.deny {
			if strings.Contains(got, d) {
				t.Errorf("%s: %q in %q", c.name, d, got)
			}
		}
	}
}
