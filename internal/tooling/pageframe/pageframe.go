// Package pageframe holds skein's screens to the agreed design page. Each frame
// of the page is a file in testdata/page, its words copied by hand once and its
// names made up; a frame skein draws is a golden, frame-<id>-80.golden, beside
// the test that draws it. A golden alone can be written again to whatever the
// code prints. The page's file can't, so a screen that drifts from it is red.
//
// There is no list of allowed differences: a ruling changes the page's file, in
// a commit that says who ruled.
package pageframe

import (
	"embed"
	"regexp"
	"slices"
	"strings"
	"testing"
)

//go:embed testdata/page
var pages embed.FS

// Frames is every frame of the page, version 29.
func Frames() []string {
	return []string{
		"1.1", "1.2", "1.3", "1.3b", "1.4", "1.5",
		"2.1", "2.2", "2.3", "2.4", "2.5", "2.6",
		"3.1", "3.2", "3.3", "3.4", "3.5", "3.6",
		"4.1", "4.2", "4.3", "4.4",
		"5.1", "5.2", "5.3",
		"6.1", "6.2", "6.3", "6.4",
		"7.1", "7.2", "7.3", "7.4", "7.5", "7.7", "7.8", "7.9",
		"8.0", "8.1", "8.2", "8.3", "8.4", "8.5", "8.6", "8.7",
	}
}

// Same fails t where got, frame id as skein draws it, does not say what the
// page's frame says. With only, it looks at those parts alone, for a test of
// what many frames share: brand, tabs, title, edge, keys or command.
func Same(t *testing.T, id, got string, only ...string) {
	t.Helper()
	page, err := pages.ReadFile("testdata/page/" + id + ".txt")
	if err != nil {
		t.Fatalf("frame %s has no page file: %v", id, err)
	}
	if d := diff(string(page), got, only...); d != "" {
		t.Errorf("frame %s is not the page's: %s\n%s", id, d, got)
	}
}

// diff is the first thing got says that page does not, or the reverse, "" where
// they say the same.
func diff(page, got string, only ...string) string {
	left := func(part string) bool {
		label, _, _ := strings.Cut(part, ":")
		return len(only) > 0 && !slices.Contains(only, label)
	}
	want, have := slices.DeleteFunc(parts(page), left), slices.DeleteFunc(parts(got), left)
	for i := range max(len(want), len(have)) {
		w, h := "nothing more", "nothing more"
		if i < len(want) {
			w = want[i]
		}
		if i < len(have) {
			h = have[i]
		}
		if w != h {
			return "the page has\n  " + w + "\nand skein draws\n  " + h
		}
	}
	return ""
}

// parts is a frame as what it says, in order, whatever its width: the brand
// line, the tabs, the title, the edge, each row, the keys and the command. A
// typed frame, which has no panel, is its lines, each joined with those it goes
// on in: a terminal breaks a long one where the page does not.
func parts(frame string) []string {
	lines := strings.Split(strings.ReplaceAll(frame, "\r\n", "\n"), "\n")
	top, low := -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "╭"):
			top = i
		case strings.HasPrefix(l, "╰"):
			low = i
		}
	}
	var out []string
	if top < 0 || low < top {
		return typed(lines)
	}
	for i, l := range lines[:top] {
		label := "above the panel"
		if i < 2 {
			label = [2]string{"brand", "tabs"}[i]
		}
		out = append(out, label+": "+fold(l))
	}
	title, edge := rim(lines[top])
	out = append(out, "title: "+title, "edge: "+edge)
	if _, foot, ok := strings.Cut(lines[low], " $ "); ok {
		out = append(out, "on the panel's low edge: "+strings.Trim(foot, " ─╯"))
	}
	out = append(out, rows(lines[top+1:low])...)
	for _, l := range lines[low+1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		keys, command, _ := strings.Cut(l, "$ ")
		out = append(out, "keys: "+fold(keys), "command: "+fold(command))
	}
	return out
}

// typed is a typed frame's lines. One goes on in the next where that is one
// column of words set in further than any line begins.
func typed(lines []string) []string {
	const further = 8
	var out []string
	open := false // the line before may go on
	for _, l := range lines {
		one := fold(l)
		in := len(l) - len(strings.TrimLeft(l, " "))
		switch {
		case one == "":
			open = false
		case open && in >= further && !strings.Contains(one, " | ") && !strings.Contains(one, " · "):
			out[len(out)-1] += " " + one
		default:
			out, open = append(out, one), true
		}
	}
	return out
}

// rim is what a panel's top edge says: its title, and what stands on its right.
func rim(top string) (title, edge string) {
	in := strings.Trim(strings.TrimSpace(top), "╭╮")
	in = strings.TrimSuffix(strings.TrimPrefix(in, "─"), "─")
	cut := regexp.MustCompile(`─+`).Split(in, 2)
	title = strings.TrimSpace(cut[0])
	if len(cut) > 1 {
		edge = strings.TrimSpace(strings.Trim(cut[1], "─"))
	}
	return title, edge
}

// rows is a panel's rows with its sides and its blank rows taken off. The lines
// of a paragraph are one row, so where a sentence wraps is no difference: lines
// with no blank row between them, none of them in columns, selected, or a
// choice, which ends on "…".
func rows(lines []string) []string {
	var out []string
	prose := false // the row before is of the paragraph in hand
	for _, l := range lines {
		text := strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│"))
		one := fold(text)
		switch alone := strings.Contains(one, " | ") || strings.HasPrefix(one, "▌") || strings.HasSuffix(one, "…"); {
		case text == "":
			prose = false
		case alone:
			out, prose = append(out, "row: "+one), false
		case prose:
			out[len(out)-1] += " " + one
		default:
			out, prose = append(out, "row: "+one), true
		}
	}
	return out
}

// gap is the blanks between two columns: how many there are is no difference.
var gap = regexp.MustCompile(`\s{2,}`)

// fold is l with each gap between columns one mark.
func fold(l string) string { return gap.ReplaceAllString(strings.TrimSpace(l), " | ") }
