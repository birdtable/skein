package repo

// Hard rule 10 (7.7): every adapter is constructed only in
// cmd/skein, and there only through app/edges' Wrap for its port, so its
// calls are recorded. This reads the Go files, not the binary: a call of an
// adapter package's constructor (New*, Open, Register) is a fault in any
// package's non-test code but cmd/skein's, and in cmd/skein's unless it sits
// inside an edges.Wrap call or is one of the named registrations and gaps in
// cmd/skein/wire_test.go (`registered`, `unwrapped`), which that package's own
// test holds to the values it wires.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 10, Name: "an adapter is constructed only in cmd/skein, through edges.Wrap", Holds: rule10Holds, Planted: rule10Planted})
}

// ctorName is a call of an adapter package that builds or registers one.
var ctorName = regexp.MustCompile(`^(New[A-Za-z0-9]*|Open|Register)$`)

// rule10Gaps are the calls outside cmd/skein that rule 10 lets stand, each keyed
// "<path>: <pkg>.<name>" and holding only for that file and call, with why. A list that grows is a rule that does not hold.
var rule10Gaps = map[string]string{
	"internal/view/read/context.go: transcript.NewCache": "view/read reads transcripts through spec.Runtime and a reader handed in, not a cache it builds",
	"internal/view/read/read.go: transcript.NewCache":    "view/read reads transcripts through spec.Runtime and a reader handed in, not a cache it builds",
}

// rule10Faults is what files, path to source, break of rule 10. allowed are
// cmd/skein's named uses ("<file>: <pkg>.<name>"), and names the adapter
// packages' names, which cmd/skein is read for even where a file does not
// import one.
func rule10Faults(files map[string][]byte, allowed map[string]bool, names map[string]bool) []string {
	var out []string
	for rel, src := range files {
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "internal/adapters/") {
			continue
		}
		out = append(out, rule10File(rel, src, allowed, names)...)
	}
	slices.Sort(out)
	return out
}

// adapterPkgNames are the names f gives the adapter packages it imports.
func adapterPkgNames(f *ast.File) map[string]bool {
	pkgs := map[string]bool{}
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // a parsed import's path is quoted
		if !strings.Contains(p, "/internal/adapters/") {
			continue
		}
		n := path.Base(p)
		if im.Name != nil {
			n = im.Name.Name
		}
		pkgs[n] = true
	}
	return pkgs
}

// rule10File is the faults of one file, rel.
func rule10File(rel string, src []byte, allowed, names map[string]bool) []string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, src, 0)
	if err != nil {
		return []string{rel + ": " + err.Error()}
	}
	inBinary := path.Dir(rel) == "cmd/skein" || path.Dir(rel) == "cmd/skein-plain" // the plain build wires its fake as cmd/skein wires (#874)
	pkgs := adapterPkgNames(f)
	if inBinary {
		for n := range names {
			pkgs[n] = true
		}
	}
	var out []string
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || !pkgs[id.Name] || !ctorName.MatchString(sel.Sel.Name) {
			return true
		}
		name := id.Name + "." + sel.Sel.Name
		line := fset.Position(call.Pos()).Line
		switch {
		case !inBinary && rule10Gaps[rel+": "+name] != "":
		case !inBinary:
			out = append(out, fmt.Sprintf("%s:%d: %s constructs an adapter outside cmd/skein (7.7 rule 10)", rel, line, name))
		case !wrapsAbove(stack) && !allowed[path.Base(rel)+": "+name]:
			out = append(out, fmt.Sprintf("%s:%d: %s is built outside an edges.Wrap call (7.7 rule 10)", rel, line, name))
		}
		return true
	})
	return out
}

// wrapsAbove is whether a node above the last in stack is a call of
// edges.Wrap<port>.
func wrapsAbove(stack []ast.Node) bool {
	return slices.ContainsFunc(stack[:len(stack)-1], func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		fn, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := fn.X.(*ast.Ident)
		return ok && id.Name == "edges" && strings.HasPrefix(fn.Sel.Name, "Wrap")
	})
}

// allowedUses reads the keys of the two maps cmd/skein/wire_test.go names its
// registrations and gaps in, so the list is kept in the one place.
func allowedUses(src []byte) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), "wire_test.go", src, 0)
	if err != nil {
		return nil, err
	}
	out, found := map[string]bool{}, map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		vs, ok := n.(*ast.ValueSpec)
		if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 || (vs.Names[0].Name != "registered" && vs.Names[0].Name != "unwrapped") {
			return true
		}
		lit, ok := vs.Values[0].(*ast.CompositeLit)
		if !ok {
			return true
		}
		found[vs.Names[0].Name] = true
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if bl, ok := kv.Key.(*ast.BasicLit); ok {
					k, _ := strconv.Unquote(bl.Value) //nolint:errcheck // a parsed literal is quoted
					out[k] = true
				}
			}
		}
		return true
	})
	if len(found) != 2 {
		return nil, fmt.Errorf("cmd/skein/wire_test.go no longer names `registered` and `unwrapped`, so rule 10 cannot read what cmd/skein may build raw")
	}
	return out, nil
}

// adapterNames are the names of the adapter packages the tree holds.
func adapterNames(tree map[string]treeFile) map[string]bool {
	out := map[string]bool{}
	for rel := range tree {
		if strings.HasPrefix(rel, "internal/adapters/") && strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") {
			out[path.Base(path.Dir(rel))] = true
		}
	}
	return out
}

// rule10Holds is rule 10 over the real tree.
func rule10Holds(t *testing.T) []string {
	tree := repoTree(t)
	allowed, err := allowedUses(tree["cmd/skein/wire_test.go"].Data)
	if err != nil {
		return []string{err.Error()}
	}
	files := map[string][]byte{}
	for _, rel := range filesIn(t, func(rel string) bool {
		return strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") &&
			(strings.HasPrefix(rel, "internal/") || strings.HasPrefix(rel, "cmd/")) && !strings.Contains(rel, "/testdata/")
	}) {
		files[rel] = tree[rel].Data
	}
	return rule10Faults(files, allowed, adapterNames(tree))
}

// rule10Planted is rule 10 over files in which main.go builds a remote door
// raw, a command builds a tmux launcher, and three uses that hold: an adapter
// inside an edges.Wrap call, a named registration, and a constructor's own package.
func rule10Planted(*testing.T) []string {
	src := func(body string) []byte {
		return []byte("package x\n\nimport (\n\t\"example.com/skein/internal/adapters/remote\"\n\t\"example.com/skein/internal/adapters/launcher/tmux\"\n)\n\n" + body + "\n")
	}
	tx := func(body string) []byte {
		return []byte("package x\n\nimport \"example.com/skein/internal/adapters/runtime/claude/transcript\"\n\n" + body + "\n")
	}
	return rule10Faults(map[string][]byte{
		"cmd/skein/main.go":                  []byte("package main\n\nfunc main() {\n\t_ = remote.New(\"x\", nil)\n}\n"),
		"cmd/skein/wire_remote.go":           src("var _ = edges.WrapDoor(remote.New(\"x\", nil), nil)"),
		"cmd/skein/wire_tmux.go":             src("var _ = tmux.Register(nil)"),
		"internal/cli/cmd/start.go":          src("var _ = tmux.New()"),
		"internal/adapters/remote/remote.go": src("var _ = remote.New(\"x\", nil)"),
		"internal/view/read/context.go":      tx("var Transcripts = transcript.NewCache()"),
		"internal/view/read/other.go":        tx("var T = transcript.NewCache()"),
		"internal/view/serve/read.go":        tx("var T = transcript.NewCache()"),
	}, map[string]bool{"wire_tmux.go: tmux.Register": true}, map[string]bool{"remote": true, "tmux": true})
}

// rule 10 holds on the tree, and its check reds a raw
// constructor call in cmd/skein, with its file and line, and one in another
// package, while an adapter built inside edges.Wrap, a named registration
// and an adapter package's own call pass.
//
// What it costs when this fails: an adapter's calls reach the outside with
// no edge event, so the record says nothing of the call that broke.
func TestRule10(t *testing.T) {
	for _, f := range rule10Holds(t) {
		t.Error(f)
	}
	want := []string{
		"cmd/skein/main.go:4: remote.New is built outside an edges.Wrap call (7.7 rule 10)",
		"internal/cli/cmd/start.go:8: tmux.New constructs an adapter outside cmd/skein (7.7 rule 10)",
		"internal/view/read/other.go:5: transcript.NewCache constructs an adapter outside cmd/skein (7.7 rule 10)",
		"internal/view/serve/read.go:5: transcript.NewCache constructs an adapter outside cmd/skein (7.7 rule 10)",
	}
	if got := rule10Planted(t); !slices.Equal(got, want) {
		t.Errorf("found:\n%q\nwant:\n%q", got, want)
	}
}
