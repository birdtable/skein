// Package gatefile reads skein's gate files, gate/members.yaml and
// gate/budgets.yaml (#3450): a format line, one list key, and one row a line,
// each row a YAML flow mapping, as a members file is written. That is
// the whole of the shape, and a file outside it is refused with its line, so
// the files stay one line per member and one line per budget, readable by a
// person, by gragas and by hatch budget's row pattern alike.
package gatefile

import (
	"fmt"
	"os"
	"strings"
)

// Format is the one format line a gate file holds.
const Format = 1

// A Row is one line's mapping: each key's value, a list's items for a list.
type Row struct {
	Line   int
	Values map[string]string
	Lists  map[string][]string
}

// Str is key's scalar value, "" when the row has none.
func (r Row) Str(key string) string { return r.Values[key] }

// List is key's list items, nil when the row has none.
func (r Row) List(key string) []string { return r.Lists[key] }

// Read is the rows of the file at path under its list key, list.
func Read(path, list string) ([]Row, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a gate file the Taskfile or a test names
	if err != nil {
		return nil, err
	}
	return Parse(string(b), list)
}

// Parse is the rows of text under its list key, list: "format: 1", then
// "list:", then a row a line, "  - {key: value, key: [a, b], ...}". Blank
// lines and lines that start with # are left out.
func Parse(text, list string) ([]Row, error) {
	var rows []Row
	format, in := false, false
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		t := strings.TrimSpace(line)
		switch {
		case t == "" || strings.HasPrefix(t, "#"):
			continue
		case t == fmt.Sprintf("format: %d", Format):
			format = true
		case strings.HasPrefix(t, "format:"):
			return nil, fmt.Errorf("line %d: %q is not format %d", n, t, Format)
		case t == list+":":
			in = true
		case strings.HasPrefix(t, "- {") && strings.HasSuffix(t, "}") && in:
			r, err := row(t[3:len(t)-1], n)
			if err != nil {
				return nil, err
			}
			rows = append(rows, r)
		default:
			return nil, fmt.Errorf("line %d: %q is not a row of %s: a row is one line, - {key: value, ...}", n, t, list)
		}
	}
	if !format {
		return nil, fmt.Errorf("no format: %d line", Format)
	}
	return rows, nil
}

// row reads one mapping's inside, "key: value, key: [a, b]".
func row(s string, n int) (Row, error) {
	r := Row{Line: n, Values: map[string]string{}, Lists: map[string][]string{}}
	for _, field := range split(s, ',') {
		k, v, ok := strings.Cut(field, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" {
			return r, fmt.Errorf("line %d: %q is not key: value", n, field)
		}
		if _, dup := r.Values[k]; dup {
			return r, fmt.Errorf("line %d: %s twice", n, k)
		}
		if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
			var items []string
			for _, it := range split(v[1:len(v)-1], ',') {
				if it = unquote(strings.TrimSpace(it)); it != "" {
					items = append(items, it)
				}
			}
			r.Lists[k] = items
			r.Values[k] = ""
			continue
		}
		r.Values[k] = unquote(v)
	}
	return r, nil
}

// split cuts s at sep outside quotes and brackets.
func split(s string, sep rune) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	for i, c := range s {
		switch {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[':
			depth++
		case c == ']':
			depth--
		case c == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if strings.TrimSpace(s[start:]) != "" {
		out = append(out, s[start:])
	}
	return out
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}
