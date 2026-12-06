package markdown

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/glamour/v2"
	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// hostile is what an agent's text may carry, none of it to be drawn: a title set, the
// screen cleared, the cursor moved home, a hyperlink, a bell, a carriage return, a C1
// control and a right-to-left override.
const hostile = "\x1b]0;owned\x07\x1b[2J\x1b[H\x1b]8;;https://example.com/x\x1b\\\a\r\u009b\u202e"

// brief is testdata/brief.md, a made-up agent's brief.
func brief(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "brief.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// golden compares got with testdata/name, and SKEIN_GOLDEN=write writes it again.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the brief differs from %s: run SKEIN_GOLDEN=write go test ./internal/surfaces/tui/markdown and read the diff\ngot:\n%s", path, got)
	}
}

// A brief renders in the theme to its golden at 80 and 120 columns, and the escape and
// control sequences an agent's text may carry are taken out before glamour reads it: the
// brief with them in it draws exactly as the brief without them (#2298).
//
// What it costs when this fails: a transcript shown in the terminal app sets the window's
// title, clears the screen or moves the cursor, or the brief's layout moves unseen.
func TestRenderStripsEscapes(t *testing.T) {
	t.Parallel()
	l := widgets.Look{Theme: ui.Contrast(), Dark: true}
	text := brief(t)
	at := strings.Index(text, "## Rules")
	dirty := text[:at] + hostile + text[at:]
	for _, width := range []int{80, 120} {
		got, err := Render(l, dirty, width)
		if err != nil {
			t.Fatal(err)
		}
		if want, err := Render(l, text, width); err != nil || got != want {
			t.Errorf("at %d columns the brief with escapes in it draws other than without them: %v\ngot:\n%q\nwant:\n%q", width, err, got, want)
		}
		for _, bad := range []string{"\x1b]", "\x1b[2J", "\x1b[H", "\a", "\r", "owned", "\u009b", "\u202e"} {
			if strings.Contains(got, bad) {
				t.Errorf("at %d columns the brief carries %q", width, bad)
			}
		}
		golden(t, "brief-"+map[int]string{80: "80", 120: "120"}[width]+".golden", got)
	}
}

// With NO_COLOR set the brief holds no escape at all, colour or other, and is its plain
// golden (#2298).
//
// What it costs when this fails: a person who turned colour off still gets it, or a log
// of the terminal app is full of escapes.
func TestNoColor(t *testing.T) {
	t.Parallel()
	l := widgets.LookFor(func(k string) string { return map[string]string{"NO_COLOR": "1"}[k] }, ui.Contrast(), true)
	got, err := Render(l, brief(t), 80)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "\x1b") {
		t.Errorf("with NO_COLOR the brief carries an escape:\n%q", got)
	}
	golden(t, "brief-80-plain.golden", got)
}

// A rendering that fails shows the cleaned text as written, under a line that says it was
// not rendered and why, and returns the error: never a blank panel (R9).
//
// What it costs when this fails: a brief glamour cannot read leaves the panel empty, and
// nobody can tell there was anything to read.
func TestAFailedRenderShowsTheTextAndSaysSo(t *testing.T) {
	t.Parallel()
	broken := func(...glamour.TermRendererOption) (*glamour.TermRenderer, error) {
		return nil, errors.New("no style\x1b[2J")
	}
	got, err := render(widgets.Look{Plain: true}, "# hub\x1b]0;owned\x07\nreads the queue", 80, broken)
	if err == nil || got != "not rendered as Markdown, shown as written: no style\n\n# hub\nreads the queue" {
		t.Errorf("a failed render: %v\n%q", err, got)
	}
}
