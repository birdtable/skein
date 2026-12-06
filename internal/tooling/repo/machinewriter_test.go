package repo

// One writer per file: machine.toml is the person's file and nobody writes it. A scan of
// the Go that ships for a write call whose arguments name the machine file: the path reader
// (ConfigPath), the config's MachineFile, or the literal "machine.toml", directly or through a
// variable assigned from one of them in the same function.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// machineNames are the names that stand for the machine file's path.
var machineNames = []string{"ConfigPath", "MachineFile"}

// writeCalls are the calls that write or move a file: write.File, and the os package's.
var writeCalls = map[string][]string{"write": {"File"}, "os": {"WriteFile", "Rename", "Create"}}

// namesMachineFile is whether e names the machine file's path, or a variable in tainted.
func namesMachineFile(e ast.Node, tainted map[string]bool) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			found = found || slices.Contains(machineNames, x.Name) || tainted[x.Name]
		case *ast.BasicLit:
			found = found || x.Kind == token.STRING && strings.Contains(x.Value, "machine.toml")
		}
		return !found
	})
	return found
}

// taint is the identifiers a function assigns from the machine file's path, to a fixed point.
func taint(body ast.Node) map[string]bool {
	tainted := map[string]bool{}
	for range 3 {
		ast.Inspect(body, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.AssignStmt:
				assigned(s.Lhs, s.Rhs, tainted)
			case *ast.ValueSpec:
				names := make([]ast.Expr, len(s.Names))
				for i, id := range s.Names {
					names[i] = id
				}
				assigned(names, s.Values, tainted)
			}
			return true
		})
	}
	return tainted
}

// assigned marks the identifiers on the left as tainted when anything on the right names the
// machine file's path.
func assigned(lhs, rhs []ast.Expr, tainted map[string]bool) {
	for _, r := range rhs {
		if !namesMachineFile(r, tainted) {
			continue
		}
		for _, l := range lhs {
			if id, ok := l.(*ast.Ident); ok {
				tainted[id.Name] = true
			}
		}
	}
}

// machineWrites are the places in src (as name:line) where a write call has the machine file's
// path among its arguments.
func machineWrites(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		tainted := taint(fn.Body)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			s, ok := c.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			x, ok := s.X.(*ast.Ident)
			if !ok || !slices.Contains(writeCalls[x.Name], s.Sel.Name) {
				return true
			}
			for _, a := range c.Args {
				if namesMachineFile(a, tainted) {
					out = append(out, fmt.Sprintf("%s:%d: %s.%s", name, fset.Position(c.Pos()).Line, x.Name, s.Sel.Name))
					break
				}
			}
			return true
		})
	}
	return out, nil
}

// What it costs when this fails: skein rewrites the person's machine.toml, with a comment
// lost, a key reordered or a limit they set changed, and the one-writer rule is a
// sentence nothing holds.
func TestNothingWritesMachineToml(t *testing.T) {
	var hits []string
	read := 0
	tree := repoTree(t)
	for _, rel := range filesIn(t, func(rel string) bool { return goSource(rel) && !strings.HasPrefix(rel, "internal/tooling/") }) {
		read++
		w, err := machineWrites(rel, tree[rel].Data)
		hits = append(hits, w...)
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 100 {
		t.Fatalf("%d Go files read: the walk missed the tree", read)
	}
	for _, h := range hits {
		t.Errorf("%s writes machine.toml, which is the person's file and nobody's to write", h)
	}
}

// The scan finds a write through the path reader, through a variable, and by the literal, and
// leaves a read and a write of another file alone.
func TestTheMachineScanFindsAWrite(t *testing.T) {
	src := []byte(`package x

import (
	"os"
	"github.com/birdtable/go-files/write"
)

func direct() { _ = write.File(machine.ConfigPath(), nil) }
func viaVar() {
	p, _ := machine.ConfigPath()
	q := p + ".bak"
	_ = os.Rename(p, q)
}
func literal() { _ = os.WriteFile(filepath.Join(dir, "machine.toml"), nil, 0o600) }
func field(c Config) { _, _ = os.Create(c.MachineFile) }
func reads() { _, _ = os.ReadFile(machine.ConfigPath()) }
func other() { _ = write.File(filepath.Join(dir, "skein.toml"), nil) }
`)
	got, err := machineWrites("x.go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"x.go:8: write.File", "x.go:12: os.Rename", "x.go:14: os.WriteFile", "x.go:15: os.Create"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
