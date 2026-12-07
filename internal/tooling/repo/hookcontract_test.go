package repo

// The hook's question and the engine's answer are declared once, in
// kernel/spec, and both programs build that declaration: skein, whose hook
// asks, and skein-engine, which answers.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

const hookContractHome = "internal/kernel/spec/enginehook.go"

func hookContractTypes() []string {
	return []string{"HookAnswer", "HookAsk", "HookCaller", "HookDecision"}
}

// hookDeclarations are the types of hookContractTypes' names that the Go
// source src, at rel, declares, an alias among them.
func hookDeclarations(t *testing.T, rel string, src []byte) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.TypeSpec); ok && slices.Contains(hookContractTypes(), s.Name.Name) {
			out = append(out, s.Name.Name)
		}
		return true
	})
	slices.Sort(out)
	return out
}

// reaches is whether from imports to, itself or through what it imports.
func reaches(imports map[string][]string, from, to string) bool {
	seen := map[string]bool{}
	next := []string{from}
	for len(next) > 0 {
		p := next[len(next)-1]
		next = next[:len(next)-1]
		if p == to {
			return true
		}
		if !seen[p] {
			seen[p] = true
			next = append(next, imports[p]...)
		}
	}
	return false
}

// What it costs when this fails: the hook and the engine each hold a copy
// of the messages, the copies drift, and a guard's refusal is read as
// something else at the other end of the socket.
func TestTheHookAndTheEngineBuildOneDefinitionOfTheirMessages(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	for _, program := range []string{"/cmd/skein", "/cmd/skein-engine"} {
		if !reaches(imports, module+program, module+"/internal/kernel/spec") {
			t.Errorf("%s does not build %s, where the hook's messages are", program[1:], hookContractHome)
		}
	}
	tree := repoTree(t)
	var home []string
	for _, rel := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") && !strings.Contains(rel, "testdata")
	}) {
		got := hookDeclarations(t, rel, tree[rel].Data)
		if rel == hookContractHome {
			home = got
			continue
		}
		for _, name := range got {
			t.Errorf("%s declares %s again: use spec.%s", rel, name, name)
		}
	}
	if !slices.Equal(home, hookContractTypes()) {
		t.Errorf("%s declares %v, want %v", hookContractHome, home, hookContractTypes())
	}

	planted := []byte("package door\n\nimport \"x/spec\"\n\ntype HookAnswer = spec.HookAnswer\n\nfunc f() {\n\ttype HookAsk struct{ Event string }\n}\n")
	if got := hookDeclarations(t, "door/planted.go", planted); !slices.Equal(got, []string{"HookAnswer", "HookAsk"}) {
		t.Errorf("the planted copies were read as %v", got)
	}
	if reaches(map[string][]string{"a": {"b"}, "b": {"a"}}, "a", "c") {
		t.Error("the planted programs reach a package neither imports")
	}
}
