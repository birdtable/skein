package tomllines

import (
	"maps"
	"testing"
)

// The line walk's tests, with FuzzKeyLines in lines_fuzz_test.go. go-toml's
// parser package is unstable: a change of it breaks these tests, not what
// skein means by a line.

// planted holds keys where a text search finds the wrong line: a key named
// in a comment above it, a value equal to a key's name, a key's words inside
// a multi-line string, a quoted key, a dotted key, an inline table's keys and
// two [[agent]] blocks.
const planted = `# cap = 9 was the old cap, and project = "x" too
project = "acme"
skein   = "0.1"   # cap
"quoted.key" = 1
summary = """
cap = 3
"""
cap = 4
a.b = 5

[agents]
hub = { kind = "cap", team = "core",
  repo = "acme/x" }

[[agent]]
name = "one"
[[agent]]
name = "two"
idle = "1h"
`

// What it costs when this fails: check, doctor or config show sends a
// person to a comment, or to another key's value, for the line of a key.
func TestKeyLinesNamesTheLineThatSetsEachKey(t *testing.T) {
	t.Parallel()
	got := KeyLines([]byte(planted))
	for path, want := range map[string]int{
		"project": 2, "skein": 3, "quoted.key": 4, "summary": 5, "cap": 8, "a": 9, "a.b": 9,
		"agents": 11, "agents.hub": 12, "agents.hub.kind": 12, "agents.hub.repo": 13,
		"agent": 15, "agent[0]": 15, "agent[0].name": 16, "agent[1]": 17, "agent[1].name": 18, "agent[1].idle": 19,
	} {
		if got[path] != want {
			t.Errorf("%s: line %d, want %d", path, got[path], want)
		}
	}
	if LineOf(got, "agents.hub.dir") != 12 || LineOf(got, "nothing.here") != 0 {
		t.Errorf("a key the file leaves out has its nearest parent's line: %d, %d", LineOf(got, "agents.hub.dir"), LineOf(got, "nothing.here"))
	}
	tables := TableLines([]byte(planted))
	want := map[string]int{"project": 1, "skein": 1, "quoted.key": 1, "summary": 3, "cap": 1, "a": 1, "agents": 3, "agent": 5}
	if !maps.Equal(tables, want) {
		t.Errorf("table lines %v, want %v", tables, want)
	}
	// A quoted key's escapes are read as TOML reads them, so "a\tb"
	// is the key a, a tab, b, and has its line.
	if got := KeyLines([]byte("x = 1\n\"a\\tb\" = 2\n")); got["a\tb"] != 2 {
		t.Errorf("an escaped key: %v", got)
	}
	// A file the parser refuses keeps the lines read before the fault.
	if got := KeyLines([]byte("cap = 4\n[x\n")); got["cap"] != 1 {
		t.Errorf("before a fault: %v", got)
	}
}

// A quoted key is named as TOML reads it: its spaces kept, its escapes
// read, a # inside its quotes part of its name. A reader looking up the name
// the decoder gave finds that key's own line, in the view the readers take
// (keyLines) as in KeyLines. The hand-written scanner this walk replaced
// trimmed the spaces, kept the backslash and cut at the #, naming
// keys the file does not hold, and the lookup fell back to the parent's line.
//
// What it costs when this fails: check or config show names, for a quoted
// key, the line of its table or of another key the file never set.
func TestAQuotedKeyIsNamedAsTOMLReadsIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		src, name string
		line      int
	}{
		{"x = 1\n[\" 0\"]\ny = 2\n", " 0", 2},
		{"x = 1\n[\"#\"]\ny = 2\n", "#", 2},
		{"x = 1\n[t]\n\"a\\tb\" = 2\n", "t.a\tb", 3},
	} {
		for view, lines := range map[string]map[string]int{"KeyLines": KeyLines([]byte(c.src)), "Named": LinesOf([]byte(c.src)).Named()} {
			if got := LineOf(lines, c.name); got != c.line {
				t.Errorf("%s of %q: %q at line %d, want %d", view, c.src, c.name, got, c.line)
			}
		}
	}
}
