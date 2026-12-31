package repo

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// gathersAgents are the files that may fill an observe.Agent, each with its
// reason. One that no longer does is a fault too, so no row outlives it.
var gathersAgents = map[string]string{ //nolint:gochecknoglobals // the test's table, read only
	"internal/app/observe/gather.go": "the one gathering",
	"internal/view/read/project.go":  "the view's own list, until the view reads what the Engine gathered",
}

// What an agent's state is derived from is gathered in one place
// (observe.Gather): no other file of the program fills an observe.Agent.
// An empty one, of an agent nothing was read of, lists nothing.
//
// What it costs when this fails: status lists the inputs itself again, one is
// left out or read another way, and it says another state of an agent than
// the Engine acts on.
func TestOnlyGatherFillsAnAgent(t *testing.T) {
	t.Parallel()
	found := map[string]bool{}
	for _, rel := range filesIn(t, goSource) {
		if !strings.HasPrefix(rel, "internal/tooling/") && fillsAnAgent(t, rel, repoTree(t)[rel].Data) {
			found[rel] = true
			if gathersAgents[rel] == "" {
				t.Errorf("%s fills an observe.Agent: take it from observe.Gather, which reads every input of a state in one place", rel)
			}
		}
	}
	for rel := range gathersAgents {
		if !found[rel] {
			t.Errorf("%s fills no observe.Agent: take its row out", rel)
		}
	}
	const imports = "package p\nimport observed \"github.com/birdtable/skein/internal/app/observe/contract\"\n"
	for body, want := range map[string]bool{
		"var a = observed.Agent{Held: true}":                            true,
		"var a = &observed.Agent{Held: true}":                           true,
		"var a = map[string]observed.Agent{\"hub\": {}}":                false,
		"var a = observed.Agent{}":                                      false,
		"type Agent struct{ Held bool }\nvar a = Agent{Held: true}":     false,
		"func f() { a := observed.Agent{}; a.Held = true; println(a) }": false, // not seen: the scan reads literals
	} {
		if got := fillsAnAgent(t, "p.go", []byte(imports+body)); got != want {
			t.Errorf("the scan reads %q as filling an agent: %v, want %v", body, got, want)
		}
	}
}

// fillsAnAgent is whether src, the file rel, holds an observe.Agent literal
// with a field in it.
func fillsAnAgent(t *testing.T, rel string, src []byte) bool {
	t.Helper()
	const contract = skeinModule + "internal/app/observe/contract"
	if !bytes.Contains(src, []byte(contract)) {
		return false // it imports no observe.Agent: not parsed
	}
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	names, fills := importNames(f), false
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || len(lit.Elts) == 0 {
			return true
		}
		if s, ok := lit.Type.(*ast.SelectorExpr); ok && s.Sel.Name == "Agent" {
			if x, ok := s.X.(*ast.Ident); ok && names[x.Name] == contract {
				fills = true
			}
		}
		return true
	})
	return fills
}
