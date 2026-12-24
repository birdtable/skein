// Package screens draws what skein prints as the README's pictures: a terminal
// window in SVG, in Rook's shape. A command's is on a light ground, with every
// colour Rook painted for a dark terminal drawn in its light-ground half; a
// screen of the app is drawn on both, in the colours the app painted for each.
//
// The pictures are made by the tests that hold the commands' output, from the
// same made-up machine, so they never show a real account or path and go stale
// the moment the output changes: `task screens` draws them again.
//
// The house's screens package, with the tool's name and the variable
// changed.
package screens

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Write is the variable `task screens` sets, so the tests draw the pictures
// rather than hold them against what is committed.
const Write = "SKEIN_SCREENS"

// Width is the terminal the pictures are of, in cells: Rook's widest line.
const Width = 96

// Keep holds out, what a command printed with colour, against
// docs/images/<name>.svg, or with SKEIN_SCREENS=write draws it there.
func Keep(t testing.TB, name, title, out string) {
	t.Helper()
	keep(t, name, title, SVG(title, out))
}

// KeepApp holds frame, a screen of the app as it is drawn for a terminal whose
// ground is dark or light, as Keep does: against docs/images/<name>-dark.svg or
// <name>-light.svg. The README shows the reader's own.
func KeepApp(t testing.TB, name, title string, dark bool, frame string) {
	t.Helper()
	g := onLight()
	if dark {
		g = onDark()
	}
	keep(t, name+"-"+g.name, title, g.window(title, parse(frame, g.colours)))
}

// keep holds got against docs/images/<name>.svg, or writes it there.
func keep(t testing.TB, name, title string, got []byte) {
	t.Helper()
	path := filepath.Join(root(t), "docs", "images", name+".svg")
	if os.Getenv(Write) == "write" {
		if err := os.WriteFile(path, got, 0o644); err != nil { //nolint:gosec // a picture in the repository
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("docs/images/%s.svg is not what `%s` prints now: run task screens", name, title)
	}
}

// root is the repository's top, where go.mod is.
func root(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("no go.mod above " + dir)
		}
		dir = up
	}
}

// The window's measures.
const (
	ink  = "#1e1e1e" // Rook's text
	dim  = "#6b7078" // Rook's dim, and the title
	cell = 8.43      // one cell at 14px monospace
	line = 21.0      // one line
	left = 22.0      // the first cell's x
	top  = 64.0      // the first line's baseline
)

// A ground is what a window is drawn on: its own colours, and those drawn in
// the place of the ones a program painted, nil for each as it is.
type ground struct {
	name         string
	fill, chrome string
	ink, dim     string
	colours      map[string]string
}

// onLight is Rook's light ground.
func onLight() ground {
	return ground{name: "light", fill: "#ffffff", chrome: "#edebe7", ink: ink, dim: dim, colours: light}
}

// onDark is a dark terminal's ground.
func onDark() ground {
	return ground{name: "dark", fill: "#1e1e1e", chrome: "#2d2d2d", ink: "#d4d4d4", dim: "#8b9099"}
}

// light is each colour Rook and fang paint for a dark ground, as its
// light-ground half (ui/style.go and ui/theme.go hold the pairs).
var light = map[string]string{
	"#f87171": "#b91c1c", // bad
	"#fbbf24": "#a16207", // attn
	"#4ade80": "#15803d", // good
	"#22d3ee": "#0e7490", // action
	"#d4d4d4": ink,       // fang's base
	"#8b9099": dim,       // fang's dim
	"#2a2a2a": "#f3f3f1", // fang's code block
}

// A style is what an SGR escape leaves set.
type style struct {
	fg, bg      string
	bold, faint bool
	reverse     bool
}

// fill is the colour s's words are drawn in on g: the ground's where the two
// are swapped.
func (s style) fill(g ground) string {
	switch {
	case s.reverse && s.bg != "":
		return s.bg
	case s.reverse:
		return g.fill
	}
	return s.front(g)
}

// front is the colour s's words have before a swap.
func (s style) front(g ground) string {
	switch {
	case s.fg != "":
		return s.fg
	case s.faint:
		return g.dim
	}
	return g.ink
}

// back is the colour behind s's words on g, "" for the window's own.
func (s style) back(g ground) string {
	if s.reverse {
		return s.front(g)
	}
	return s.bg
}

// A span is a run of text in one style, starting at a cell.
type span struct {
	at   int
	text string
	st   style
}

var escape = regexp.MustCompile("\x1b(?:\\[([0-9;]*)m|\\[[0-9;?]*[A-Za-z]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\))")

// parse is out as lines of spans, with every escape but colour dropped, and a
// colour that colours holds drawn as the one it gives.
func parse(out string, colours map[string]string) [][]span {
	var lines [][]span
	var st style
	for _, raw := range strings.Split(out, "\n") {
		var spans []span
		col, last := 0, 0
		add := func(text string) {
			if text == "" {
				return
			}
			spans = append(spans, span{at: col, text: text, st: st})
			col += ansi.StringWidth(text)
		}
		for _, m := range escape.FindAllStringSubmatchIndex(raw, -1) {
			add(raw[last:m[0]])
			last = m[1]
			if m[2] >= 0 {
				st = st.apply(raw[m[2]:m[3]], colours)
			}
		}
		add(raw[last:])
		lines = append(lines, spans)
	}
	return trimmed(lines)
}

// trimmed drops the blank lines at either end, and each line's trailing
// spaces that paint nothing.
func trimmed(lines [][]span) [][]span {
	for i := range lines {
		for len(lines[i]) > 0 {
			n := len(lines[i]) - 1
			last := lines[i][n]
			t := strings.TrimRight(last.text, " ")
			if (last.st.bg != "" || last.st.reverse) && t != last.text {
				break
			}
			if t != "" {
				lines[i][n].text = t
				break
			}
			lines[i] = lines[i][:n]
		}
	}
	for len(lines) > 0 && len(lines[0]) == 0 {
		lines = lines[1:]
	}
	for len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// apply is s after the SGR parameters codes.
func (s style) apply(codes string, colours map[string]string) style {
	ps := strings.Split(codes, ";")
	for i := 0; i < len(ps); i++ {
		switch n, _ := strconv.Atoi(ps[i]); { //nolint:errcheck // "" is 0, a reset
		case n == 0:
			s = style{}
		case n == 1:
			s.bold = true
		case n == 2:
			s.faint = true
		case n == 7:
			s.reverse = true
		case n == 22:
			s.bold, s.faint = false, false
		case n == 27:
			s.reverse = false
		case n == 39:
			s.fg = ""
		case n == 49:
			s.bg = ""
		case (n == 38 || n == 48) && i+4 < len(ps) && ps[i+1] == "2":
			c := rgb(ps[i+2:i+5], colours)
			if n == 38 {
				s.fg = c
			} else {
				s.bg = c
			}
			i += 4
		}
	}
	return s
}

// rgb is r, g and b as a colour, or the one colours gives in its place.
func rgb(p []string, colours map[string]string) string {
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(p[i]) //nolint:errcheck // 0 where unreadable
	}
	c := fmt.Sprintf("#%02x%02x%02x", v[0], v[1], v[2])
	if l, ok := colours[c]; ok {
		return l
	}
	return c
}

// blocks are the glyphs drawn as rectangles, since no two fonts draw them
// alike: x and width in cells, y and height in lines, from the line's top.
var blocks = map[rune][4]float64{
	'█': {0, 1, 0, 1},
	'▀': {0, 1, 0, 0.5},
	'▄': {0, 1, 0.5, 0.5},
	'▌': {0, 0.5, 0, 1},
	'▐': {0.5, 0.5, 0, 1},
	'▖': {0, 0.5, 0.5, 0.5},
	'▗': {0.5, 0.5, 0.5, 0.5},
	'▘': {0, 0.5, 0, 0.5},
	'▝': {0.5, 0.5, 0, 0.5},
	'▁': {0, 1, 0.875, 0.125},
}

// SVG is out, what a command printed, as a window with title in its bar and
// the command at a prompt above what it printed.
func SVG(title, out string) []byte {
	return onLight().window(title, append([][]span{{{text: "$", st: style{fg: dim}}, {at: 2, text: title}}, nil}, parse(out, light)...))
}

// window is lines as a window on g, with title in its bar.
func (g ground) window(title string, lines [][]span) []byte {
	cols := 48
	for _, l := range lines {
		if n := len(l); n > 0 {
			cols = max(cols, l[n-1].at+ansi.StringWidth(l[n-1].text)+4)
		}
	}
	w := int(float64(cols)*cell + 2*left)
	h := int(top + float64(len(lines)-1)*line + 24)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="ui-monospace, SFMono-Regular, Menlo, Consolas, monospace" font-size="14" role="img" aria-label="%s">`+"\n",
		w, h, w, h, html.EscapeString(title))
	fmt.Fprintf(&b, `<rect x="0.5" y="0.5" width="%d" height="%d" rx="10" fill="%s" stroke="%s"/>`+"\n", w-1, h-1, g.fill, g.chrome)
	fmt.Fprintf(&b, `<path d="M0 10a10 10 0 0 1 10-10h%da10 10 0 0 1 10 10v24H0z" fill="%s"/>`+"\n", w-20, g.chrome)
	b.WriteString(`<circle cx="20" cy="17" r="6" fill="#ff5f57"/><circle cx="40" cy="17" r="6" fill="#febc2e"/><circle cx="60" cy="17" r="6" fill="#28c840"/>` + "\n")
	fmt.Fprintf(&b, `<text x="%d" y="22" fill="%s" font-size="12" text-anchor="middle">%s</text>`+"\n", w/2, g.dim, html.EscapeString(title))
	for i, l := range lines {
		base := top + float64(i)*line
		for _, s := range l {
			g.draw(&b, s, base)
		}
	}
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

// draw writes one span at baseline base: its ground, its blocks, and its
// words, each glyph placed on its cell so every font keeps the columns.
func (g ground) draw(b *strings.Builder, s span, base float64) {
	x := func(c int) float64 { return left + float64(c)*cell }
	topOf := base - 15.5
	if back := s.st.back(g); back != "" {
		fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`+"\n",
			x(s.at), topOf, float64(ansi.StringWidth(s.text))*cell, line, back)
	}
	var word []rune
	var xs []string
	flush := func() {
		if len(word) == 0 {
			return
		}
		weight := ""
		if s.st.bold {
			weight = ` font-weight="700"`
		}
		fmt.Fprintf(b, `<text x="%s" y="%.0f" fill="%s"%s>%s</text>`+"\n",
			strings.Join(xs, " "), base, s.st.fill(g), weight, html.EscapeString(string(word)))
		word, xs = word[:0], xs[:0]
	}
	c := s.at
	for _, r := range s.text {
		switch blk, ok := blocks[r]; {
		case r > 0x2800 && r <= 0x28ff:
			flush()
			brailleDots(b, r, x(c), topOf, s.st.fill(g))
		case r == ' ' || r == ' ':
			flush()
		case ok:
			flush()
			fmt.Fprintf(b, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`+"\n",
				x(c)+blk[0]*cell, topOf+blk[2]*line, blk[1]*cell+0.3, blk[3]*line+0.3, s.st.fill(g))
		default:
			word = append(word, r)
			xs = append(xs, fmt.Sprintf("%.2f", x(c)))
		}
		c += ansi.StringWidth(string(r))
	}
	flush()
}

// brailleDots draws a braille cell as its dots, two across and four down,
// since no two fonts draw them alike either.
func brailleDots(b *strings.Builder, r rune, x0, top float64, fill string) {
	bits := [8][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}}
	for i, d := range bits {
		if (r-0x2800)&(1<<i) == 0 {
			continue
		}
		fmt.Fprintf(b, `<circle cx="%.2f" cy="%.2f" r="%.2f" fill="%s"/>`+"\n",
			x0+(float64(d[0])+0.5)*cell/2, top+(float64(d[1])+0.5)*line/4, cell*0.21, fill)
	}
}
