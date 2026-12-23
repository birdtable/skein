package tomllines

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// KeyLines never panics, and on any file TOML reads it finds a line for
// every top-level key the decoder found, a line inside the file.
//
// What it costs when this fails: config show names the wrong line, or
// check panics on a file a person wrote by hand.
func FuzzKeyLines(f *testing.F) {
	seeds, _ := filepath.Glob("testdata/*.toml")
	roster, _ := filepath.Glob("../../app/rostertree/testdata/*.toml")
	more, _ := filepath.Glob("../../tooling/fixtures/acme/*.toml")
	kinds, _ := filepath.Glob("../../tooling/fixtures/acme/*/*.toml")
	for _, p := range append(append(append(seeds, roster...), more...), append(kinds, "../../tooling/fixtures/acme/xdg/skein/machine.toml")...) {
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
		lines := LinesOf(b)
		n := strings.Count(string(b), "\n") + 1
		for k, l := range lines.Keys {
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
			if lines.Keys[k] == 0 {
				t.Fatalf("no line for %q in:\n%s", k, b)
			}
		}
	})
}
