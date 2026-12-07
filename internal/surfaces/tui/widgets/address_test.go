package widgets

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-console/uitest"
	"github.com/birdtable/go-console/uitest/golden"
	"github.com/charmbracelet/x/ansi"
)

// fakeCodes gives the same modules for any text, and keeps the text it was asked for.
type fakeCodes struct {
	grid  [][]bool
	err   error
	asked *[]string
}

func (f fakeCodes) Encode(text string) ([][]bool, error) {
	if f.asked != nil {
		*f.asked = append(*f.asked, text)
	}
	return f.grid, f.err
}

// pattern is a code's smallest size, no symmetry that would hide a flip or a turn.
func pattern() [][]bool {
	const n = 21
	grid := make([][]bool, n)
	for y := range grid {
		grid[y] = make([]bool, n)
		for x := range grid[y] {
			grid[y][x] = (x+2*y)%3 == 0 || y == 0
		}
	}
	return grid
}

const example = "https://box.example.com:7777"

// modules reads drawn half blocks back: true where the module is dark.
func modules(drawn string, darkGround bool) [][]bool {
	var out [][]bool
	for line := range strings.SplitSeq(drawn, "\n") {
		var top, bottom []bool
		for _, r := range line {
			top = append(top, (r == '█' || r == '▀') != darkGround)
			bottom = append(bottom, (r == '█' || r == '▄') != darkGround)
		}
		out = append(out, top, bottom)
	}
	return out
}

// What it costs when this fails: a phone is pointed at a code that does not scan, or
// that says something else than the text above it.
func TestAddressDrawsTheModulesOnEitherGround(t *testing.T) {
	t.Parallel()
	grid := pattern()
	for _, dark := range []bool{false, true} {
		_, l := looks()
		l.Dark = dark
		var asked []string
		got := Address(l, fakeCodes{grid: grid, asked: &asked}, example, 80, 24)
		if !slices.Equal(asked, []string{example}) {
			t.Errorf("the encoder was asked for %q", asked)
		}
		text, code, found := strings.Cut(got, "\n\n")
		if !found || text != example {
			t.Fatalf("dark ground %v: no address above the code:\n%s", dark, got)
		}
		read := modules(code, dark)
		for y, row := range read {
			for x, m := range row {
				gx, gy := x-quiet, y-quiet
				want := gx >= 0 && gx < len(grid) && gy >= 0 && gy < len(grid) && grid[gy][gx]
				if m != want {
					t.Fatalf("dark ground %v: module %d,%d reads %v", dark, x, y, m)
				}
			}
		}
		// 29 modules across draw in 15 rows, the last row's lower half past the zone
		if len(read) != 30 || len(read[0]) != 29 {
			t.Errorf("dark ground %v: %d by %d modules", dark, len(read[0]), len(read))
		}
	}
}

// What it costs when this fails: a part of a code is drawn, or an address is cut, or a
// screen goes past the terminal's edge.
func TestAddressWithNoRoomOrNoCode(t *testing.T) {
	t.Parallel()
	_, l := looks()
	good := fakeCodes{grid: pattern()}
	for _, c := range []struct {
		name          string
		codes         CodeEncoder
		width, height int
		want          string
	}{
		{"narrow", good, 20, 40, "no room for the code: it needs 29 columns and 18 rows"},
		{"short", good, 60, 16, "no room for the code: it needs 29 columns and 17 rows"},
		{"failed", fakeCodes{err: errors.New("too long")}, 60, 40, "no code: too long"},
		{"empty grid", fakeCodes{}, 60, 40, "no code: the encoder gave no modules"},
		{"ragged grid", fakeCodes{grid: [][]bool{{true}, {true}}}, 60, 40, "no code: the encoder's modules are not square"},
	} {
		got := Address(l, c.codes, example, c.width, c.height)
		text, note, _ := strings.Cut(got, "\n\n")
		if strings.ReplaceAll(text, "\n", "") != example || strings.Join(strings.Fields(note), " ") != c.want {
			t.Errorf("%s:\n%s", c.name, got)
		}
		for line := range strings.SplitSeq(got, "\n") {
			if ansi.StringWidth(line) > c.width {
				t.Errorf("%s: a line passes %d columns: %q", c.name, c.width, line)
			}
		}
	}
	if got := Address(l, good, "", 60, 40); got != "unread" {
		t.Errorf("an empty address drew %q", got)
	}
}

// The screen as reviewed, as text and as a picture. -update writes them again.
func TestAddressGolden(t *testing.T) {
	t.Parallel()
	rich, plain := looks()
	rich.Dark = true
	uitest.Golden(t, "address-80", Address(plain, fakeCodes{grid: pattern()}, example, 80, 24))
	golden.File(t, "address-dark.svg", uitest.SVG("address", Address(rich, fakeCodes{grid: pattern()}, example, 80, 24), 80))
}
