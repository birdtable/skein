package rostertree

import (
	"os"
	"path/filepath"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// Whatever bytes are handed to Parse, it returns a formation or an error and
// never panics, and a formation it returns is one tree: every agent is
// reached from the operator exactly once, so nothing that walks it loops.
// The seeds run in every `go test`; `go test -fuzz FuzzParse` looks further,
// as the owner's other tools fuzz their parsers.
//
// What it costs when this fails: skein fleet check panics on a typo, or status
// walks a loop the check let through and never returns.
func FuzzParse(f *testing.F) {
	seeds, err := filepath.Glob(filepath.Join("testdata", "*.toml"))
	if err != nil || len(seeds) == 0 {
		f.Fatalf("no seeds in testdata: %v", err)
	}
	for _, p := range seeds {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"ssh\"\ncap = 2\n[launcher]\nhost = \"box\"\n"))
	f.Add([]byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" +
		"[[agent]]\nname = \"a\"\nreports_to = \"b\"\n[[agent]]\nname = \"b\"\nreports_to = \"a\"\n"))
	f.Add([]byte("[[agent]]\nname = \"\"\n[teams.x]\nshare = -1\n"))
	f.Add([]byte("cap = 1e999\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := ParseRoster("skein.toml", b)
		if err != nil {
			return
		}
		seen := map[string]int{}
		var walk func(name string, depth int)
		walk = func(name string, depth int) {
			if depth > len(got.Agents) {
				t.Fatalf("the tree below %s is deeper than there are agents:\n%s", name, b)
			}
			for _, c := range got.Children(name) {
				seen[c.Name]++
				walk(c.Name, depth+1)
			}
		}
		walk(domainroster.Operator, 0)
		for _, a := range got.Agents {
			if seen[a.Name] != 1 {
				t.Fatalf("%s is reached %d times from the operator:\n%s", a.Name, seen[a.Name], b)
			}
		}
	})
}
