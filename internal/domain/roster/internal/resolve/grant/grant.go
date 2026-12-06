// Package grant resolves the roster's grant keys: allow, mcp
// and add_dirs, which a lower level may add to only within what a higher
// level allows. Without a ceiling the rule is today's: the most specific
// level that sets the list replaces it whole. A level may write a ceiling,
// <key>_ceiling (allow_ceiling), and then every more specific level's entry
// must fall within it; one outside it is refused, naming its line and the
// ceiling's, and is left out of the list.
package grant

import (
	"fmt"
	"strings"
)

// CeilingKey is the key a level writes a ceiling for key under: allow's is
// allow_ceiling.
func CeilingKey(key string) string { return key + "_ceiling" }

// An Entry is one value of a list and the line that wrote it.
type Entry struct {
	V     string
	Level string // machine, project, kind or agent
	File  string
	Line  int
}

func (e Entry) at() string { return fmt.Sprintf("%s:%d", e.File, e.Line) }

// A Ceiling is what one level's <key>_ceiling allows, and its line.
type Ceiling struct {
	Level, File string
	Line        int
	Allows      []string
}

func (c Ceiling) at() string { return fmt.Sprintf("%s:%d", c.File, c.Line) }

// A Layer is one level's setting of a grant key and of its ceiling. Set is
// whether the level writes the list, and an empty list is still one it
// wrote; Ceiling is nil where the level writes none.
type Layer struct {
	Level   string
	Set     bool
	Entries []Entry
	Ceiling *Ceiling
}

// A Finding is an entry outside a ceiling of a more general level: the
// entry, the ceiling, and the sentence check prints, which names both lines.
type Finding struct {
	Entry   Entry
	Ceiling Ceiling
	Text    string
}

// Merge is key's list over ls, general first: the most specific layer that
// sets it, whole, less each entry outside a ceiling written by a more
// general layer, which is a finding. With no ceiling it is today's rule.
func Merge(key string, ls []Layer) ([]Entry, []Finding) {
	var out []Entry
	var finds []Finding
	for i, l := range ls {
		if !l.Set {
			continue
		}
		out = nil
		for _, e := range l.Entries {
			if c := outside(e.V, ls[:i]); c != nil {
				finds = append(finds, Finding{Entry: e, Ceiling: *c, Text: fmt.Sprintf("%s: %s %q is outside the %s at %s, which %s sets to %s",
					e.at(), key, e.V, CeilingKey(key), c.at(), c.Level, allows(c.Allows))})
				continue
			}
			out = append(out, e)
		}
	}
	return out, finds
}

// outside is the first ceiling among the general layers that v is not
// within, nil for none.
func outside(v string, general []Layer) *Ceiling {
	for _, g := range general {
		if g.Ceiling != nil && !within(v, g.Ceiling.Allows) {
			return g.Ceiling
		}
	}
	return nil
}

func allows(vs []string) string {
	if len(vs) == 0 {
		return "nothing"
	}
	return strings.Join(vs, ", ")
}

// within is whether v falls within any entry of ceiling.
func within(v string, ceiling []string) bool {
	for _, c := range ceiling {
		if Covers(c, v) {
			return true
		}
	}
	return false
}

// Covers is whether the ceiling entry c allows v: the same value; a tool's
// name alone, which allows every rule of that tool (Bash allows
// Bash(git push:*)); a rule Tool(prefix:*), which allows the tool's rules
// whose pattern starts with prefix; or a value ending in *, which allows
// every value that starts with what comes before it (an mcp server's name
// or a folder).
func Covers(c, v string) bool {
	if c == v {
		return true
	}
	tool, pat, rule := split(v)
	ctool, cpat, crule := split(c)
	switch {
	case !crule && rule && ctool == tool:
		return true
	case crule && rule && ctool == tool && strings.HasSuffix(cpat, ":*"):
		return strings.HasPrefix(pat, strings.TrimSuffix(cpat, ":*"))
	case !crule && !rule && strings.HasSuffix(c, "*"):
		return strings.HasPrefix(v, strings.TrimSuffix(c, "*"))
	}
	return false
}

// split reads a permission rule Tool(pattern) into its tool and pattern;
// rule is false for a value that is not one.
func split(v string) (tool, pat string, rule bool) {
	i := strings.IndexByte(v, '(')
	if i <= 0 || !strings.HasSuffix(v, ")") {
		return v, "", false
	}
	return v[:i], v[i+1 : len(v)-1], true
}
