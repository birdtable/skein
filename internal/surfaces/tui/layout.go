package tui

import (
	"strconv"

	"github.com/birdtable/skein/internal/surfaces/tui/keys"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// The smallest terminal the app draws on. Below it the frame is one line saying so,
// never a broken screen.
const (
	MinWidth  = 60
	MinHeight = 16
)

// A boardCol is a board column: its head, the fewest cells it takes, and the narrowest
// terminal that shows it. The table's order is its priority, first kept longest: as the
// terminal narrows the last column goes first, and a column dropped is never squeezed or
// wrapped in its place.
type boardCol struct {
	head string
	min  int
	from int
}

// boardCols is the root's board columns, by priority. The bands are the widths the page
// is held to, so 60 shows the agent and its state, 80 adds the ticket, 120 the branch and 200 the idle time.
func boardCols() []boardCol {
	return []boardCol{
		{"agent", 12, MinWidth},
		{"state", 8, MinWidth},
		{"ticket", 8, 80},
		{"branch", 16, 120},
		{"idle", 6, 200},
	}
}

// tooSmall is the one line a terminal below the minimum gets, or "" when it is big enough.
func tooSmall(width, height int) string {
	if width >= MinWidth && height >= MinHeight {
		return ""
	}
	return "skein needs " + strconv.Itoa(MinWidth) + "x" + strconv.Itoa(MinHeight) +
		" at least; this terminal is " + strconv.Itoa(width) + "x" + strconv.Itoa(height)
}

// shown is how many of the board's columns a terminal of width cells shows.
func shown(width int) int {
	n := 0
	for _, c := range boardCols() {
		if width >= c.from {
			n++
		}
	}
	return n
}

// board draws rows under the columns the width shows, with the selected cell marked by
// ">" (the row's first cell where its column is dropped). The rows are every row at every
// width: only columns go.
func board(l widgets.Look, rows [][]string, sel keys.Selection, width int) string {
	n := shown(width)
	cols := make([]widgets.Column, n)
	for i := range n {
		cols[i] = widgets.Column{Head: boardCols()[i].head, Min: boardCols()[i].min}
	}
	cells := make([][]string, len(rows))
	for i, r := range rows {
		cells[i] = make([]string, n)
		copy(cells[i], r)
		if i == sel.Row {
			at := min(sel.Col, n-1)
			cells[i][at] = "> " + cells[i][at]
		}
	}
	return widgets.Table(l, cols, cells, width)
}
