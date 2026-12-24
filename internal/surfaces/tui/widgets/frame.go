package widgets

// The app's frame, the same on every screen: the brand line, the tabs, one
// panel titled with the screen, and the key bar. Each is a function from data
// to lines, cut at the width, so a golden holds it.

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"
)

// mark is skein's mark made of type: the pair, then the lead.
const (
	markPair = ":"
	markLead = "●"
)

// markStyle is the mark's half i, 0 the pair and 1 the lead, in the look's
// Mark gradient for the ground: none where the look has no mark colours.
func (l Look) markStyle(i int) lipgloss.Style {
	s := lipgloss.NewStyle().Bold(true)
	if l.Mark == nil {
		return s
	}
	stops := l.Mark.Light
	if l.Dark {
		stops = l.Mark.Dark
	}
	if stops[i] == "" {
		return s
	}
	return s.Foreground(lipgloss.Color(stops[i]))
}

// spread is left and right on one line of width cells, right against the
// edge, with two cells at least between them; left is cut first.
func spread(left, right string, width int) string {
	rw := ansi.StringWidth(right)
	if right == "" {
		return ansi.Truncate(left, width, "…")
	}
	left = ansi.Truncate(left, max(width-rw-2, 0), "…")
	gap := max(width-ansi.StringWidth(left)-rw, 2)
	return ansi.Truncate(left+strings.Repeat(" ", gap)+right, width, "…")
}

// Brand is the brand line: the mark, the name and the version, dim, and on
// the right engine where it is not "", in the attention tone where fault says
// so, else dim: the Engine is named only when it is not up. fix is the command
// that mends it, after it where the whole line has room, "" for none. One under
// way comes with its own mark, ◐.
func Brand(l Look, version, engine, fix string, fault bool, width int) string {
	left := " " + l.markStyle(0).Render(markPair) + l.markStyle(1).Render(markLead) + " " +
		l.style(ui.ToneStrong).Render("skein") + "  " + l.style(ui.ToneMuted).Render(version)
	right := ""
	if engine != "" {
		tone := ui.ToneMuted
		if fault {
			tone = ui.ToneAttn
		}
		if !strings.HasPrefix(engine, "◐ ") {
			engine = "○ " + engine
		}
		right = l.style(tone).Render(engine) + " "
		if with := l.style(tone).Render(engine+" · "+fix) + " "; fix != "" && barWidth(left, with) <= width {
			right = with
		}
	}
	return l.out(spread(left, right, width))
}

// A Tab is one tab of the tab bar: its name, how many things in it need a
// person, and whether it is the one lit.
type Tab struct {
	Name  string
	Needs int
	On    bool
}

// TabBar is the tabs on one line: the first, then a rule, then the rest, each
// need a bare count in the attention tone, and more as "+N", muted. The lit tab
// is told by its colour, and by brackets in a plain look, which has none.
func TabBar(l Look, tabs []Tab, more, width int) string {
	return l.out(ansi.Truncate(l.tabs(tabs, more), width, "…"))
}

// TabsWidth is how many cells the tab bar takes.
func TabsWidth(l Look, tabs []Tab, more int) int { return ansi.StringWidth(l.tabs(tabs, more)) }

// tabs is the tab bar's line, uncut.
func (l Look) tabs(tabs []Tab, more int) string {
	var b strings.Builder
	for i, t := range tabs {
		switch {
		case i == 1:
			b.WriteString(" " + l.style(ui.ToneMuted).Render("│"))
		case i > 1 && tabs[i-1].Needs > 0:
			b.WriteString(" ") // a count has no blank of its own after it, as a name has
		}
		b.WriteString(" ")
		switch {
		case t.On && l.Plain:
			b.WriteString("[" + t.Name + "]")
		case t.On:
			b.WriteString(l.style(ui.ToneAction).Bold(true).Render(" " + t.Name + " "))
		default:
			b.WriteString(l.style(ui.ToneMuted).Render(" " + t.Name + " "))
		}
		if t.Needs > 0 {
			b.WriteString(" " + l.style(ui.ToneAttn).Bold(true).Render(strconv.Itoa(t.Needs)))
		}
	}
	if more > 0 {
		if len(tabs) == 1 {
			b.WriteString(" " + l.style(ui.ToneMuted).Render("│") + " ")
		} else if tabs[len(tabs)-1].Needs > 0 {
			b.WriteString(" ")
		}
		b.WriteString(" " + l.style(ui.ToneMuted).Render("+"+strconv.Itoa(more)))
	}
	return b.String()
}

// A PanelRow is one row of a panel: its text, whether it is the selected
// row, and whether it heads a group.
type PanelRow struct {
	Text string
	Sel  bool
	Head bool
	Dim  bool
	Attn bool // drawn in the attention colour: something is new
	Says bool // a sentence of the screen's own, not a row: it starts where a head does
}

// A Rim is what a panel's edges say: its title and, muted on the right, Edge
// on the top one, and Foot, a command, after "$" on the bottom one.
type Rim struct{ Title, Edge, Foot string }

// Panel is one rounded box of height lines and width cells: rim on its edges,
// its foot only where it fits whole, then rows, the selected one marked with a
// bar, and blank rows to the height.
func Panel(l Look, rim Rim, rows []PanelRow, width, height int) []string {
	inner := max(width-2, 0)
	b := l.style(ui.ToneMuted)
	t := " " + rim.Title + " "
	e := ""
	if rim.Edge != "" {
		e = " " + rim.Edge + " "
	}
	fill := max(inner-1-ansi.StringWidth(t)-ansi.StringWidth(e)-1, 1)
	top := b.Render("╭─") + l.style(ui.ToneStrong).Render(t) + b.Render(strings.Repeat("─", fill)) + b.Render(e) + b.Render("─╮")
	out := []string{l.out(ansi.Truncate(top, width, "…"))}
	for i := range max(height-2, 0) {
		text := ""
		if i < len(rows) {
			text = panelRow(l, rows[i], inner)
		}
		pad := strings.Repeat(" ", max(inner-ansi.StringWidth(text), 0))
		out = append(out, l.out(b.Render("│")+text+pad+b.Render("│")))
	}
	low := b.Render("╰" + strings.Repeat("─", inner) + "╯")
	if left := inner - ansi.StringWidth(" $ "+rim.Foot+" ") - 1; rim.Foot != "" && left > 0 {
		low = b.Render("╰"+strings.Repeat("─", left)+" $ ") + l.style(ui.ToneAction).Render(rim.Foot) + b.Render(" ─╯")
	}
	return append(out, l.out(low))
}

// panelRow is r drawn inside a panel of inner cells.
func panelRow(l Look, r PanelRow, inner int) string {
	switch {
	case r.Says && r.Dim:
		return l.style(ui.ToneMuted).Render(ansi.Truncate(" "+r.Text, inner, "…"))
	case r.Says:
		return ansi.Truncate(" "+r.Text, inner, "…")
	case r.Sel:
		return l.style(ui.ToneAction).Bold(true).Render(ansi.Truncate("▌› "+r.Text, inner, "…"))
	case r.Head:
		return l.style(ui.ToneStrong).Render(ansi.Truncate(" "+r.Text, inner, "…"))
	case r.Attn:
		return l.style(ui.ToneAttn).Render(ansi.Truncate("   "+r.Text, inner, "…"))
	case r.Dim:
		return l.style(ui.ToneMuted).Render(ansi.Truncate("   "+r.Text, inner, "…"))
	}
	return ansi.Truncate("   "+r.Text, inner, "…")
}

// A Key is one key of the key bar: its cap and what it does. With no cap it is
// words alone, for what is typed and is no key.
type Key struct {
	Cap, Words string
	Least      bool // left out first where the keys do not fit
}

// KeyBar is the keys on one line, each cap in reverse with its words after,
// and on the right the typed command that does the same, after "$", where every
// key but the Least fits beside it. Keys that do not fit are left out whole,
// never cut mid word: the Least first, then from the second last back. The
// last, the way out, stays, and help lists every key.
func KeyBar(l Look, keys []Key, typed string, width int) string {
	right := ""
	if typed != "" {
		right = l.style(ui.ToneMuted).Render("$ ") + l.style(ui.ToneAction).Render(typed) + " "
	}
	if !BarHolds(l, keys, typed, width) {
		right = "" // a key is the only way to do its thing here; the command is a second one
	}
	left := l.keys(keys)
	if must := necessary(keys); right != "" && barWidth(l.keys(must), "$ "+typed+" ") > width {
		return l.out(l.tight(must) + " " + strings.TrimSuffix(right, " "))
	}
	for len(keys) > 2 && barWidth(left, right) > width {
		out := slices.IndexFunc(keys, func(k Key) bool { return k.Least })
		if out < 0 {
			out = len(keys) - 2
		}
		keys = slices.Delete(slices.Clone(keys), out, out+1)
		left = l.keys(keys)
	}
	return l.out(spread(left, right, width))
}

// BarHolds is whether the key bar has room for typed beside every key but the
// Least.
func BarHolds(l Look, keys []Key, typed string, width int) bool {
	must := necessary(keys)
	return barWidth(l.keys(must), "$ "+typed+" ") <= width || ansi.StringWidth(l.tight(must)+" $ "+typed) <= width
}

// barWidth is the cells left and right take on one line, two between them.
func barWidth(left, right string) int {
	if right == "" {
		return ansi.StringWidth(left)
	}
	return ansi.StringWidth(left) + 2 + ansi.StringWidth(right)
}

// necessary is keys but the Least.
func necessary(keys []Key) []Key {
	return slices.DeleteFunc(slices.Clone(keys), func(k Key) bool { return k.Least })
}

// keys is ks on one line, each cap in reverse with its words after.
func (l Look) keys(ks []Key) string { return " " + strings.Join(l.caps(ks), "  ") }

// tight is keys with a blank less between two, for a line that is just too long.
func (l Look) tight(ks []Key) string { return " " + strings.Join(l.caps(ks), " ") }

// caps is each of ks: its cap in reverse and its words.
func (l Look) caps(ks []Key) []string {
	parts := make([]string, 0, len(ks))
	for _, k := range ks {
		if k.Cap == "" {
			parts = append(parts, " "+k.Words)
			continue
		}
		parts = append(parts, l.style(ui.ToneStrong).Reverse(!l.Plain).Render(" "+k.Cap+" ")+" "+k.Words)
	}
	return parts
}
