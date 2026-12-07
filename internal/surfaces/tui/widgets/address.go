package widgets

import (
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// A CodeEncoder turns text into a QR code's modules: a square of rows, true where a
// module is dark, with no quiet zone round it. The widget holds no encoding of its own.
type CodeEncoder interface {
	Encode(text string) ([][]bool, error)
}

// quiet is the light border a scanner needs round a code, in modules.
const quiet = 4

// Address is an address as text and, below it, as a code to point a phone at, within
// width by height cells. The text is wrapped, never cut. A code is drawn whole or not at
// all, since a part of one does not scan: where there is no room, or no code, a line
// says why. An empty address is unread.
//
// The code is block characters alone, two modules to a cell, so it is the same with
// NO_COLOR: on a dark ground the light modules are the ones inked.
func Address(l Look, codes CodeEncoder, address string, width, height int) string {
	address = ansi.Strip(address)
	if address == "" {
		return l.out(l.style(ui.ToneMuted).Render(ansi.Truncate("unread", width, "")))
	}
	text := ansi.Hardwrap(address, width, true)
	note := func(s string) string {
		return l.out(text + "\n\n" + l.style(ui.ToneMuted).Render(ansi.Wrap(s, width, "")))
	}
	grid, err := codes.Encode(address)
	if err == nil {
		err = square(grid)
	}
	if err != nil {
		return note("no code: " + err.Error())
	}
	across := len(grid) + 2*quiet
	down := (across + 1) / 2
	if tall := strings.Count(text, "\n") + 2 + down; across > width || tall > height {
		return note(fmt.Sprintf("no room for the code: it needs %d columns and %d rows", across, tall))
	}
	return l.out(text + "\n\n" + blocks(grid, l.Dark))
}

// square is whether grid is a code at all.
func square(grid [][]bool) error {
	if len(grid) == 0 {
		return errors.New("the encoder gave no modules")
	}
	for _, row := range grid {
		if len(row) != len(grid) {
			return errors.New("the encoder's modules are not square")
		}
	}
	return nil
}

// blocks draws grid and its quiet zone in half blocks, the upper half of a cell one row
// of modules and the lower half the next.
func blocks(grid [][]bool, darkGround bool) string {
	ink := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		dark := y >= 0 && y < len(grid) && x >= 0 && x < len(grid) && grid[y][x]
		return dark != darkGround
	}
	across := len(grid) + 2*quiet
	var b strings.Builder
	for y := 0; y < across; y += 2 {
		if y > 0 {
			b.WriteByte('\n')
		}
		for x := range across {
			switch top, bottom := ink(x, y), ink(x, y+1); {
			case top && bottom:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bottom:
				b.WriteRune('▄')
			default:
				b.WriteByte(' ')
			}
		}
	}
	return b.String()
}
