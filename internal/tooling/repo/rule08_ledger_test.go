package repo

// Hard rule 8 (7.7): the ledger, runs.jsonl, is opened for write only to
// append, and no code rewrites a line of it. Every call that writes a file
// in internal/facts/ledger, and every one elsewhere on a path drawn from
// ledger.Path, ledger.FileName or "runs.jsonl", either opens it with
// O_APPEND and without O_TRUNC, or is a fault: a WriteFile, a Create, a
// Rename, a Truncate or a WriteAt rewrites what is there.

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 8, Name: "the ledger is only appended to", Holds: rule08Holds, Planted: rule08Planted})
}

// ledgerPkg is the package that writes the ledger: each of its writes is one.
const ledgerPkg = "internal/facts/ledger/"

// ledgerNames are what names the ledger's file in code outside its package.
var ledgerNames = []string{"ledger.Path(", "ledger.FileName", `"runs.jsonl"`}

// rewrites are the os calls that write a file other than by appending to
// it, and the *os.File methods that write anywhere but its end.
var rewrites = []string{"WriteFile", "Create", "Rename", "Truncate", "Remove"}

// rule08Holds is ledgerRewrites over the tree's Go code, its tests aside.
func rule08Holds(t *testing.T) []string {
	files := map[string][]byte{}
	for f, file := range repoTree(t) {
		if strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, "_test.go") && (strings.HasPrefix(f, "internal/") || strings.HasPrefix(f, "cmd/")) {
			files[f] = file.Data
		}
	}
	return ledgerRewrites(files)
}

// rule08Planted is ledgerRewrites over a planted ledger that truncates its
// file, and a planted command that writes the ledger's path whole.
func rule08Planted(*testing.T) []string {
	return ledgerRewrites(map[string][]byte{
		ledgerPkg + "append.go": []byte(`package ledger
func Append(p string) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_TRUNC|os.O_CREATE, 0o600)
	_ = f
	return err
}`),
		"internal/cli/cmd/clean.go": []byte(`package cmd
func clean() error {
	p, err := ledger.Path()
	if err != nil {
		return err
	}
	return os.WriteFile(p, nil, 0o600)
}`),
	})
}

// ledgerRewrites is every write of the ledger in files that is not an
// append, as file:line and what it does. A file that does not parse is a
// fault too: a check that cannot read the code holds nothing.
func ledgerRewrites(files map[string][]byte) []string {
	var out []string
	fset := token.NewFileSet()
	for name, src := range files {
		inLedger := strings.HasPrefix(name, ledgerPkg)
		if !inLedger && !slices.ContainsFunc(ledgerNames, func(n string) bool { return bytes.Contains(src, []byte(n)) }) {
			continue
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		r := ledgerFile{fset: fset, name: name, src: src, inLedger: inLedger}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				out = append(out, r.funcRewrites(fn)...)
			}
		}
	}
	slices.Sort(out)
	return out
}

// A ledgerFile is one Go file read for the ledger's writes.
type ledgerFile struct {
	fset     *token.FileSet
	name     string
	src      []byte
	inLedger bool // a file of the ledger's own package: each write is the ledger's
}

// text is n's source.
func (r ledgerFile) text(n ast.Node) string {
	return string(r.src[r.fset.Position(n.Pos()).Offset:r.fset.Position(n.End()).Offset])
}

// names is whether n's source names the ledger's file.
func (r ledgerFile) names(n ast.Node) bool {
	s := r.text(n)
	return slices.ContainsFunc(ledgerNames, func(w string) bool { return strings.Contains(s, w) })
}

// held are the names fn assigns the ledger's path to.
func (r ledgerFile) held(fn *ast.FuncDecl) map[string]bool {
	held := map[string]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Rhs) != 1 || !r.names(as.Rhs[0]) {
			return true
		}
		for _, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok && id.Name != "_" {
				held[id.Name] = true
			}
		}
		return true
	})
	return held
}

// funcRewrites is each write in fn that is not an append to the ledger.
func (r ledgerFile) funcRewrites(fn *ast.FuncDecl) []string {
	held := r.held(fn)
	onLedger := func(args []ast.Expr) bool {
		return r.inLedger || slices.ContainsFunc(args, func(a ast.Expr) bool {
			id, ok := a.(*ast.Ident)
			return ok && held[id.Name] || r.names(a)
		})
	}
	var out []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if why := r.callFault(call, onLedger); why != "" {
				out = append(out, fmt.Sprintf("%s:%d: %s", r.name, r.fset.Position(call.Pos()).Line, why))
			}
		}
		return true
	})
	return out
}

// callFault is what call does to the ledger other than append, "" for
// nothing.
func (r ledgerFile) callFault(call *ast.CallExpr, onLedger func([]ast.Expr) bool) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, _ := sel.X.(*ast.Ident)
	isOS := pkg != nil && pkg.Name == "os"
	switch {
	case isOS && sel.Sel.Name == "OpenFile" && len(call.Args) == 3 && onLedger(call.Args[:1]):
		return flagFault(r.text(call.Args[1]))
	case isOS && slices.Contains(rewrites, sel.Sel.Name) && onLedger(call.Args):
		return fmt.Sprintf("os.%s rewrites the ledger; a line is only ever appended", sel.Sel.Name)
	case r.inLedger && slices.Contains([]string{"WriteAt", "Truncate", "Seek"}, sel.Sel.Name):
		return sel.Sel.Name + " writes the ledger elsewhere than its end"
	}
	return ""
}

// flagFault is what is wrong with an OpenFile's flags on the ledger: a
// write without O_APPEND, or a truncate. A read-only open is no write.
func flagFault(flags string) string {
	writes := strings.Contains(flags, "O_WRONLY") || strings.Contains(flags, "O_RDWR")
	switch {
	case strings.Contains(flags, "O_TRUNC"):
		return "the ledger is opened with O_TRUNC, which empties it"
	case writes && !strings.Contains(flags, "O_APPEND"):
		return "the ledger is opened for write without O_APPEND, so a write can land on a line"
	}
	return ""
}

// the tree's code only appends to the ledger, and a planted
// truncate in the ledger and a planted WriteFile on its path elsewhere are
// each found, by file and line.
//
// What it costs when this fails: a night's record of every action and its
// reason can be rewritten, and the morning reads what the code left, not
// what happened.
func TestRule08Ledger(t *testing.T) {
	if got := rule08Holds(t); len(got) != 0 {
		t.Errorf("the tree rewrites the ledger:\n%s", strings.Join(got, "\n"))
	}
	want := []string{
		"internal/cli/cmd/clean.go:7: os.WriteFile rewrites the ledger; a line is only ever appended",
		ledgerPkg + "append.go:3: the ledger is opened with O_TRUNC, which empties it",
	}
	if got := rule08Planted(t); !slices.Equal(got, want) {
		t.Errorf("the planted rewrites:\n got %q\nwant %q", got, want)
	}
}
