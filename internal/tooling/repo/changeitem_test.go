package repo

// A change file's body as the release's batch reads it (#3457): changie writes each body under
// .changes/unreleased into .changes/<version>.md as it is (.changie.yaml's changeFormat is
// {{.Body}}), so each one is a Markdown list item that begins "- ". The body is read here the
// way YAML gives it to changie, in each shape a change file takes: a block (body: |- and the
// indented lines below), a single- or double-quoted string, or a plain one.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every change file's body is a list item: its first line begins "- ", and each line after it
// begins "- " too, or is indented under the one before. The test names the file and the line
// that is not.
//
// What it costs when this fails: a change file without its "- " passes the push and breaks the
// release's batch, whose version file then holds a paragraph inside its list, mended by hand at
// the re-batch (#4259 and #4260 in 26g).
func TestEveryChangeFileIsAListItem(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("..", "..", "..", ".changes", "unreleased", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, fault := range listItemFaults(filepath.Join(".changes", "unreleased", filepath.Base(f)), b) {
			t.Error(fault)
		}
	}
}

// The rule finds a body without its "- " in each shape YAML writes one, at its line, and passes
// a list item in each, a continued one included.
func TestTheListItemRuleFindsAMissingDash(t *testing.T) {
	t.Parallel()
	const at = "2026-12-06T03:00:00Z"
	for _, c := range []struct {
		name, file, want string
	}{
		{"a block", "body: |-\n  - A deny rule can say why.\ntime: " + at + "\n", ""},
		{"a block without it", "body: |-\n  A deny rule can say why.\ntime: " + at + "\n", "x.yaml:2: "},
		{"a block's second item", "body: |\n  - One.\n  - Two.\ntime: " + at + "\n", ""},
		{"a block's continued item", "body: |-\n  - One,\n    and its tail.\ntime: " + at + "\n", ""},
		{"a block's loose line", "body: |-\n  - One.\n\n  Then a paragraph.\ntime: " + at + "\n", "x.yaml:4: "},
		{"single-quoted", "body: '- A key it doesn''t know is a warning.'\ntime: " + at + "\n", ""},
		{"single-quoted without it", "body: 'A key it doesn''t know is a warning.'\ntime: " + at + "\n", "x.yaml:1: "},
		{"single-quoted over two lines", "body: '- A key,\n  folded.'\ntime: " + at + "\n", ""},
		{"double-quoted", "body: \"- A \\\"quoted\\\" word.\"\ntime: " + at + "\n", ""},
		{"double-quoted without it", "body: \"A word.\"\ntime: " + at + "\n", "x.yaml:1: "},
		{"plain", "body: '- plain' \ntime: " + at + "\n", ""},
		{"plain without it", "time: " + at + "\nbody: A plain line\n", "x.yaml:2: "},
		{"a folded block", "body: >-\n  - One line,\n  folded.\ntime: " + at + "\n", ""},
		{"no body", "time: " + at + "\n", "x.yaml: no body"},
	} {
		got := strings.Join(listItemFaults("x.yaml", []byte(c.file)), "\n")
		if (c.want == "") != (got == "") || !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want a fault starting %q", c.name, got, c.want)
		}
	}
}

// listItemFaults are the lines of the change file b, named name, whose body is not a list item.
func listItemFaults(name string, b []byte) []string {
	lines, ok := changeBody(strings.Split(string(b), "\n"))
	if !ok {
		return []string{name + ": no body: a change file holds body: and the words a person running skein would notice"}
	}
	var out []string
	first := true
	for _, l := range lines {
		switch {
		case strings.TrimSpace(l.text) == "":
		case strings.HasPrefix(l.text, "- "), !first && strings.HasPrefix(l.text, " "):
			first = false
		default:
			out = append(out, fmt.Sprintf("%s:%d: %q is not a list item: a change file's body begins \"- \", and so does each line after, or it is indented under the one before, since the batch writes it into .changes/<version>.md as it is", name, l.n, cutRunes(l.text, 60)))
			first = false
		}
	}
	return out
}

// A bodyLine is one line of a body as YAML gives it, with the line of the file it came from.
type bodyLine struct {
	text string
	n    int
}

// changeBody is the value of the top-level body key in the YAML lines of a change file, line by
// line: a literal block keeps its lines, less their indent; a folded block, a quoted string and a
// plain one fold into one line, at the key's line. ok is false where there is no body key.
func changeBody(lines []string) ([]bodyLine, bool) {
	for i, l := range lines {
		rest, ok := strings.CutPrefix(l, "body:")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		var more []string // the indented lines below the key
		for _, m := range lines[i+1:] {
			if m != "" && !strings.HasPrefix(m, " ") {
				break
			}
			more = append(more, m)
		}
		switch {
		case strings.HasPrefix(rest, "|"):
			return literalBlock(more, i+2), true
		case strings.HasPrefix(rest, ">"):
			return []bodyLine{{foldLines(more), i + 2}}, true
		case strings.HasPrefix(rest, "'"):
			s := strings.TrimPrefix(foldLines(append([]string{rest}, more...)), "'")
			s, _, _ = strings.Cut(strings.ReplaceAll(s, "''", "\x00"), "'")
			return []bodyLine{{strings.ReplaceAll(s, "\x00", "'"), i + 1}}, true
		case strings.HasPrefix(rest, `"`):
			s := strings.TrimPrefix(foldLines(append([]string{rest}, more...)), `"`)
			s, _, _ = strings.Cut(strings.NewReplacer(`\\`, "\x01", `\"`, "\x00").Replace(s), `"`)
			return []bodyLine{{strings.NewReplacer("\x00", `"`, "\x01", `\`).Replace(s), i + 1}}, true
		}
		return []bodyLine{{foldLines(append([]string{rest}, more...)), i + 1}}, true
	}
	return nil, false
}

// literalBlock is a literal block's lines, from file line n, less the first line's indent; trailing
// empty lines go.
func literalBlock(lines []string, n int) []bodyLine {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	indent := -1
	var out []bodyLine
	for i, l := range lines {
		if indent < 0 && strings.TrimSpace(l) != "" {
			indent = len(l) - len(strings.TrimLeft(l, " "))
		}
		if indent > 0 && len(l) >= indent {
			l = l[indent:]
		}
		out = append(out, bodyLine{l, n + i})
	}
	return out
}

// foldLines is lines as one, each trimmed and joined by a space, as YAML folds a flow scalar.
func foldLines(lines []string) string {
	var parts []string
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// cutRunes is s at most n runes long.
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
