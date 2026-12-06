package widgets

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// A Column is a table's head and the fewest cells its column may be drawn in.
type Column struct {
	Head string
	Min  int
}

// cellPad is the cells a column spends beside its text: one each side, and the rule
// between it and the next.
const cellPad = 3

// Table is rows under their columns in width cells: lipgloss's table, a rule under the
// head and between the columns. A long cell wraps, never cut. Where the columns'
// smallest widths do not fit, the last columns are dropped, never squeezed, and a muted
// line under the table names each one dropped.
func Table(l Look, cols []Column, rows [][]string, width int) string {
	keep := len(cols)
	for keep > 1 && need(cols[:keep]) > width {
		keep--
	}
	heads := make([]string, keep)
	for i := range keep {
		heads[i] = cols[i].Head
	}
	body := make([][]string, len(rows))
	for i, r := range rows {
		body[i] = make([]string, keep)
		copy(body[i], r)
	}
	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderStyle(l.style(ui.ToneMuted)).
		Headers(heads...).
		Rows(body...).
		Width(width).
		Wrap(true).
		StyleFunc(func(row, _ int) lipgloss.Style {
			s := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return s.Inherit(l.style(ui.ToneStrong))
			}
			return s
		})
	out := t.String()
	if dropped := cols[keep:]; len(dropped) > 0 {
		names := make([]string, len(dropped))
		for i, c := range dropped {
			names[i] = c.Head
		}
		note := "+" + strconv.Itoa(len(dropped)) + " hidden: " + strings.Join(names, ", ")
		out += "\n" + l.style(ui.ToneMuted).Render(ansi.Truncate(note, width, "…"))
	}
	return l.out(out)
}

// need is the cells the columns take at their smallest.
func need(cols []Column) int {
	n := -1
	for _, c := range cols {
		n += c.Min + cellPad
	}
	return n
}
