package widgets

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// the looks the widgets are drawn in: go-console's contrast theme on a light ground, in
// colour and with NO_COLOR set
func looks() (rich, plain Look) {
	return Look{Theme: ui.Contrast()},
		LookFor(func(k string) string { return map[string]string{"NO_COLOR": "1"}[k] }, ui.Contrast(), false)
}

// sample is a table of three agents, one with a cell longer than its column
func sample() ([]Column, [][]string) {
	return []Column{{"agent", 10}, {"state", 7}, {"doing", 16}, {"ticket", 6}, {"since", 5}}, [][]string{
		{"hub", "working", "reads the queue and hands the next ticket to whoever is free", "#12", "09:14"},
		{"builder-2", "idle", "", "#40", "08:02"},
		{"shop-lead", "waiting", "asks the operator", "—", "07:55"},
	}
}

// each widget at width w, by name, in the order the golden holds them
func draw(l Look, w int) [][2]string {
	cols, rows := sample()
	return [][2]string{
		{"table", Table(l, cols, rows, w)},
		{"gauge 0.42", Gauge(l, 0.42, w)},
		{"gauge 0.85", Gauge(l, 0.85, w)},
		{"gauge 0.95", Gauge(l, 0.95, w)},
		{"gauge 1.00", Gauge(l, 1, w)},
		{"gauge unread", Gauge(l, math.NaN(), w)},
		{"spark", Spark(l, []float64{0, 1, 2, 3, math.NaN(), 5, 8, 13, 21, 13, 8, 5, 3, 2, 1, 0}, w)},
		{"chip", Chip(l, ui.ToneAttn, "waiting") + " " + Chip(l, ui.ToneGood, "idle")},
		{"strip", Strip(l, []Fact{{"agents", "12", ui.TonePlain}, {"waiting", "2", ui.ToneAttn}, {"account", "93%", ui.ToneAttn}, {"disk", "unread", ui.ToneMuted}, {"phase", "building", ui.ToneGood}}, w)},
		{"tabs", Tabs(l, []string{"overview", "list", "graph", "history", "activity"}, 1, w)},
	}
}

// Each widget at 80 columns, plain and in colour, against testdata/golden/widgets-80.golden;
// at 60 and 120 no line passes the width and a gauge fills it; with NO_COLOR, no escape.
// SKEIN_GOLDEN=write writes the golden again.
//
// What it costs when this fails: a screen of the terminal app draws a part other than
// the one reviewed, or past the terminal's edge, or in colour where colour was refused.
func TestWidgetsGolden(t *testing.T) {
	t.Parallel()
	rich, plain := looks()
	var b strings.Builder
	for _, w := range draw(plain, 80) {
		b.WriteString("== " + w[0] + " (NO_COLOR)\n" + w[1] + "\n")
	}
	for _, w := range draw(rich, 80) {
		b.WriteString("== " + w[0] + " (colour)\n")
		for line := range strings.SplitSeq(w[1], "\n") {
			b.WriteString(strconv.Quote(line) + "\n")
		}
	}
	path := filepath.Join("testdata", "golden", "widgets-80.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("the widgets at 80 columns differ from %s: run SKEIN_GOLDEN=write go test -run TestWidgetsGolden and read the diff", path)
	}
	for _, w := range []int{60, 80, 120} {
		for _, l := range []Look{plain, rich} {
			for _, d := range draw(l, w) {
				for line := range strings.SplitSeq(d[1], "\n") {
					if n := ansi.StringWidth(line); n > w {
						t.Errorf("%s at %d is %d cells wide: %q", d[0], w, n, line)
					}
				}
				if strings.HasPrefix(d[0], "gauge 0") || d[0] == "gauge 1.00" {
					if n := ansi.StringWidth(d[1]); n != w {
						t.Errorf("%s at %d fills %d cells, not the width", d[0], w, n)
					}
				}
				if l.Plain && strings.ContainsRune(d[1], '\x1b') {
					t.Errorf("%s at %d holds an escape under NO_COLOR: %q", d[0], w, d[1])
				}
			}
		}
	}
}

// A gauge is good up to Near, amber past it and red at the line, from the one threshold.
//
// What it costs when this fails: a screen warns at another point than its neighbour, or
// says nothing at a full account.
func TestGaugeThreshold(t *testing.T) {
	t.Parallel()
	rich, _ := looks()
	for _, c := range []struct {
		frac float64
		want ui.Tone
	}{{0, ui.ToneGood}, {0.85, ui.ToneGood}, {0.90, ui.ToneGood}, {0.91, ui.ToneAttn}, {0.99, ui.ToneAttn}, {1, ui.ToneBad}, {1.3, ui.ToneBad}} {
		if got := GaugeTone(c.frac); got != c.want {
			t.Errorf("GaugeTone(%v) is %v, want %v", c.frac, got, c.want)
		}
		// the bar is drawn in that tone's colour, and no other tone's
		bar := Gauge(rich, c.frac, 40)
		for _, tone := range []ui.Tone{ui.ToneGood, ui.ToneAttn, ui.ToneBad} {
			pre, _, _ := strings.Cut(rich.style(tone).Render("x"), "x")
			if has, want := strings.Contains(bar, pre), tone == c.want; has != want {
				t.Errorf("Gauge(%v) in %v's colour: %v, want %v", c.frac, tone, has, want)
			}
		}
	}
	if Near != 0.90 {
		t.Errorf("Near is %v: a gauge turns amber past 90%%", Near)
	}
}

// A table keeps every column whose smallest width fits, wraps a long cell whole, and
// names each column it had to drop.
//
// What it costs when this fails: a reader is shown a cut sentence as if it were whole,
// or a table that lost a column without a word.
func TestTableKeepsItsColumns(t *testing.T) {
	t.Parallel()
	rich, _ := looks()
	cols, rows := sample()
	out := ansi.Strip(Table(rich, cols, rows, 80))
	head, _, _ := strings.Cut(out, "\n")
	for _, c := range cols {
		if !strings.Contains(head, c.Head) {
			t.Errorf("at 80 the head drops %s: %q", c.Head, head)
		}
	}
	if strings.Contains(out, "hidden") || strings.Contains(out, "…") {
		t.Errorf("at 80 a column or a cell is cut:\n%s", out)
	}
	words := strings.Join(strings.Fields(out), " ")
	for w := range strings.FieldsSeq(rows[0][2]) {
		if !strings.Contains(words, w) {
			t.Errorf("the long cell lost %q:\n%s", w, out)
		}
	}
	if n := strings.Count(out, "\n") + 1; n <= len(rows)+2 {
		t.Errorf("the long cell did not wrap: %d lines\n%s", n, out)
	}
	narrow := ansi.Strip(Table(rich, cols, rows, 40))
	if !strings.Contains(narrow, "+3 hidden: doing, ticket, since") {
		t.Errorf("at 40 the dropped columns are not named:\n%s", narrow)
	}
	if !strings.Contains(strings.Split(narrow, "\n")[0], "state") {
		t.Errorf("at 40 a column that fits is dropped:\n%s", narrow)
	}
}

// No widget file names a colour or writes an escape: every colour is a role of the theme.
//
// What it costs when this fails: a widget is drawn in a colour no theme chose, and
// NO_COLOR or a light terminal cannot take it out.
func TestNoWidgetNamesAColour(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob("*.go")
	literal := regexp.MustCompile(`#[0-9a-fA-F]{3,6}\b|\\x1b|\\033|\\u001b|Color\("`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := literal.Find(b); m != nil {
			t.Errorf("%s names a colour or an escape: %s", f, m)
		}
	}
}
