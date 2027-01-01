package repo

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/programs"
)

// programProseHeld counts, file by file, the sentences that still call the
// Engine or the database program by its file's name. The counts only fall: a
// sentence that is mended comes off, and one more is red.
const programProseHeld = "testdata/programprose-held.txt"

// fileNamesInProse counts the strings of src that hold a program's file name
// among other words. The name alone is an argument or a path's part, and is
// right as it is.
func fileNamesInProse(t *testing.T, rel string, src []byte) int {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, 0)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		l, ok := node.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(l.Value)
		if err == nil && strings.Contains(s, " ") && (strings.Contains(s, programs.Engine().Name) || strings.Contains(s, programs.Database().Name)) {
			n++
		}
		return true
	})
	return n
}

// What a person reads names the parts "Skein Engine" and "Skein Database",
// by spec.EngineTitle and spec.DatabaseTitle. A sentence about the file to
// start or replace keeps the file's name and takes it from
// programs.Engine().Name, so it is no string here.
//
// What it costs when this fails: skein calls one program by two names, and
// a person looks for a "skein-engine" that no screen of the system shows.
func TestProseNamesTheProgramsByTheirTitles(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	found := map[string]int{}
	for _, rel := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "testdata") && !strings.HasPrefix(rel, "internal/tooling/")
	}) {
		if n := fileNamesInProse(t, rel, tree[rel].Data); n > 0 {
			found[rel] = n
		}
	}
	b, err := os.ReadFile(programProseHeld)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string]int{}
	for line := range bytes.Lines(b) {
		l := strings.TrimSpace(string(line))
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		var n int
		var rel string
		if _, err := fmt.Sscan(l, &n, &rel); err != nil {
			t.Fatalf("%s: %q is not a count and a file: %v", programProseHeld, l, err)
		}
		held[rel] = n
	}
	files := maps.Clone(held)
	maps.Copy(files, found)
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		switch {
		case found[rel] > held[rel]:
			t.Errorf("%s calls a program by its file's name in %d sentences, and %d are held: say spec.EngineTitle or spec.DatabaseTitle", rel, found[rel], held[rel])
		case found[rel] < held[rel]:
			t.Errorf("%s has %d such sentences left: say so in %s, which holds %d", rel, found[rel], programProseHeld, held[rel])
		}
	}

	planted := []byte("package door\n\nconst a, b, c = \"skein-engine\", \"skein-engine is not up\", `no skein-database here`\n")
	if got := fileNamesInProse(t, "door/planted.go", planted); got != 2 {
		t.Errorf("the planted sentences were counted as %d, want 2", got)
	}
}
