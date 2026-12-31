package repo

// A reason code, its words and the engine's names are written down in one
// place each: every face takes them from there.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldElsewhere is each of held that the Go source src, at rel, writes out
// as a string of its own.
func heldElsewhere(t *testing.T, rel string, src []byte, held map[string]bool) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if s, err := strconv.Unquote(l.Value); err == nil && held[s] {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

// What it costs when this fails: two faces word one refusal two ways, or
// one looks for the engine under a name nothing gives it.
func TestReasonsAndTheEnginesNamesAreWrittenOnce(t *testing.T) {
	t.Parallel()
	held := map[string]bool{spec.EngineProgram: true, spec.EngineLaunchAgent: true}
	for code, c := range reasons.Codes() {
		held[code], held[c.Words] = true, true
	}
	for _, p := range programs.All() {
		held[p.Shown()] = true
	}
	homes := []string{"internal/kernel/reasons/reasons.go", "internal/kernel/spec/enginenames.go", "internal/kernel/programs/programs.go"}
	tree := repoTree(t)
	for _, rel := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "testdata") && !slices.Contains(homes, rel)
	}) {
		for _, s := range heldElsewhere(t, rel, tree[rel].Data, held) {
			t.Errorf("%s writes %q out: take it from %s", rel, s, strings.Join(homes, " or "))
		}
	}

	planted := []byte("package door\n\nconst a, b = \"cap.reached\", `skein-engine`\n")
	if got := heldElsewhere(t, "door/planted.go", planted, held); !slices.Equal(got, []string{"cap.reached", spec.EngineProgram}) {
		t.Errorf("the planted copies were read as %v", got)
	}
}
