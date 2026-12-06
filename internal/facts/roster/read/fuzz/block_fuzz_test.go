// Package fuzz holds the roster reader's fuzz targets that reach past
// FuzzFormation: what a person writes in a roster file, skein did not write.
package fuzz

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/birdtable/skein/internal/facts/roster/read"
)

// show is the name the reader gives the file in what it says.
const show = "kinds/builder.toml"

// atLine is an error that names the file and a line in it.
var atLine = regexp.MustCompile(`^` + regexp.QuoteMeta(show) + `:[1-9][0-9]*: `)

// FuzzRuntimeBlock reads any file for its runtime, as a kind's file, and
// resolves it over a project's: whatever the file holds, the reader never
// panics, every error it returns names the file's line, and every finding
// names the file. The seeds are the reader's own testdata, the clash of the
// old plain key with the table and a block with a table in it, and seed1, a
// deep table under a runtime's block.
func FuzzRuntimeBlock(f *testing.F) {
	for _, name := range []string{"runtime-clash.toml", "runtime-block.toml"} {
		b, err := os.ReadFile(filepath.Join("..", "testdata", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	project := []byte("[runtime]\nuse = \"claude\"\n\n[runtime.claude]\nchrome = false\n")
	f.Fuzz(func(t *testing.T, src []byte) {
		base, _, err := read.RuntimeBlocks("project", "skein.toml", project)
		if err != nil {
			t.Fatalf("the project's file: %v", err)
		}
		got, finds, err := read.RuntimeBlocks("kind", show, src)
		if err != nil {
			if !atLine.MatchString(err.Error()) {
				t.Fatalf("an error without its line: %v", err)
			}
			return
		}
		for _, fd := range finds {
			if fd.At.File != show {
				t.Errorf("a finding that does not name the file: %+v", fd)
			}
		}
		read.Resolve(base, got)
		read.Resolve(got, base)
	})
}
