package qrcode

import (
	"strings"
	"testing"
)

// finder is whether the 7 by 7 at x, y is a code's corner square: a dark ring, a light
// ring inside it, and a dark middle.
func finder(grid [][]bool, x, y int) bool {
	for dy := range 7 {
		for dx := range 7 {
			ring := max(abs(dx-3), abs(dy-3))
			if grid[y+dy][x+dx] != (ring != 2) {
				return false
			}
		}
	}
	return true
}

func abs(n int) int { return max(n, -n) }

// What it costs when this fails: the modules are read inverted or shifted, and no phone
// reads the code drawn from them.
func TestEncodeGivesASquareWithThreeCorners(t *testing.T) {
	t.Parallel()
	grid, err := Encoder{}.Encode("https://box.example.com:7777")
	if err != nil {
		t.Fatal(err)
	}
	n := len(grid)
	// a code is 21 modules across and 4 more for each version after the first
	if n < 21 || (n-21)%4 != 0 {
		t.Fatalf("%d modules across", n)
	}
	for _, row := range grid {
		if len(row) != n {
			t.Fatalf("a row of %d in a code %d across", len(row), n)
		}
	}
	for _, at := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
		if !finder(grid, at[0], at[1]) {
			t.Errorf("no corner square at %v", at)
		}
	}
}

func TestEncodeRefusesTextNoCodeHolds(t *testing.T) {
	t.Parallel()
	if _, err := (Encoder{}).Encode(strings.Repeat("x", 4000)); err == nil {
		t.Error("4000 characters made a code")
	}
}
