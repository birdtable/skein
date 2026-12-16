package formation

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// The one test file of the line walk. go-toml's parser package is
// unstable: a change of it breaks these tests, not what skein means by a line.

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

// An unknown key is told with its file, its line and its whole path, an
// inline table's included, which go-toml's own error leaves out: refused
// in the security class, warned elsewhere (#1780).
func TestAnUnknownKeyIsToldWithItsLine(t *testing.T) {
	t.Parallel()
	head := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n# moddel = 1\n[agents]\nhub = { kind = \"b\", repo = \"acme/x\",\n  "
	f, err := Parse("skein.toml", []byte(head+"moddel = \"opus\" }\n"))
	if err != nil || len(f.Unknown()) != 1 || f.Unknown()[0].Line != 8 || f.Unknown()[0].Msg != "agents.hub.moddel is not a key skein knows" {
		t.Errorf("warned: %v %+v", err, f)
	}
	_, err = Parse("skein.toml", []byte(head+"scop = [\"x\"] }\n"))
	if err == nil || err.Error() != "skein.toml:8: agents.hub.scop is not a key skein knows" {
		t.Errorf("refused: %v", err)
	}
}

// A value of the wrong type is told with its key and the type it wants,
// never the Go struct field that holds it: go-toml names the code's type,
// which moves with the code and means nothing to the person who wrote the
// file.
func TestAWrongTypeNamesTheKeyNotTheGoField(t *testing.T) {
	t.Parallel()
	_, err := Parse("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = \"two\"\n"))
	if err == nil || err.Error() != "skein.toml:4: cap: cannot decode TOML string into a value of type int" {
		t.Errorf("refused: %v", err)
	}
}

// KeyLines never panics, and on any file TOML reads it finds a line for
// every top-level key the decoder found, a line inside the file.
//
// What it costs when this fails: config show names the wrong line, or
// check panics on a file a person wrote by hand.
func FuzzKeyLines(f *testing.F) {
	seeds, _ := filepath.Glob("testdata/*.toml")
	more, _ := filepath.Glob("../config/testdata/acme/*.toml")
	kinds, _ := filepath.Glob("../config/testdata/acme/*/*.toml")
	for _, p := range append(append(seeds, more...), append(kinds, "../config/testdata/xdg/skein/machine.toml")...) {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(planted))
	f.Add([]byte("a = \"\"\"\nb = 1\n\"\"\"\n[t]\nc = [\n 1,\n 2 ]\n'd.e' = 3\n"))
	f.Add([]byte("x = 'it''s'\n\"q\\\"k\" = 1\n[[y]]\n[[y]]\nz = { a = 1 }\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		lines := readLines(b)
		n := strings.Count(string(b), "\n") + 1
		for k, l := range lines.keys {
			if l < 1 || l > n {
				t.Fatalf("%s at line %d of %d", k, l, n)
			}
		}
		m := map[string]any{}
		if err := toml.Unmarshal(b, &m); err != nil {
			return
		}
		for k := range m {
			if strings.ContainsAny(k, ".[") {
				continue // a quoted key with a dot or a bracket reads as a path
			}
			if lines.keys[k] == 0 {
				t.Fatalf("no line for %q in:\n%s", k, b)
			}
		}
	})
}
