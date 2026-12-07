package repo

// The record has one writer: outside internal/engine/store, nothing opens
// a database with store.Open or store.OpenFleet, which write on their own;
// it is opened with store.OpenWriter or store.OpenFleetWriter, whose one
// goroutine makes every write. Two writers of
// one DuckDB file would race each other's transactions, and DuckDB lets one
// process write a file.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// storePkg is the store adapter, below the module.
const storePkg = "internal/engine/store"

// writerOf is, for one of the store's opens that writes on its own, the
// open of the same database through its one writer; raw is false for any
// other name.
func writerOf(open string) (instead string, raw bool) {
	switch open {
	case "Open":
		return "OpenWriter", true
	case "OpenFleet":
		return "OpenFleetWriter", true
	}
	return "", false
}

// storeOpens is each call of the store package's Open in files, by the
// name file imports it as: a position and what to call instead.
func storeOpens(fset *token.FileSet, files []*ast.File, storeImport string) []string {
	var out []string
	for _, f := range files {
		name := ""
		for _, im := range f.Imports {
			if p, err := strconv.Unquote(im.Path.Value); err == nil && p == storeImport {
				name = path.Base(p)
				if im.Name != nil {
					name = im.Name.Name
				}
			}
		}
		if name == "" || name == "_" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			instead, raw := writerOf(sel.Sel.Name)
			if id, ok := sel.X.(*ast.Ident); ok && raw && id.Name == name {
				out = append(out, fmt.Sprintf("%s opens the record with %s.%s: open it with %s.%s, its one writer", fset.Position(sel.Pos()), name, sel.Sel.Name, name, instead))
			}
			return true
		})
	}
	return out
}

// What it costs when this fails: a second writer opens the record beside
// the engine's, and two goroutines' transactions race on one file.
func TestTheRecordHasOneWriter(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	r := root(t)
	importers := 0
	for pkg, deps := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		if rel == storePkg || !slices.Contains(deps, module+"/"+storePkg) {
			continue
		}
		importers++
		fset, files, _ := goFiles(t, r, rel)
		for _, f := range storeOpens(fset, files, module+"/"+storePkg) {
			t.Error(f)
		}
	}
	t.Logf("%d packages import the store", importers)
}

// The check above, against planted files: a call of Open by the package's
// own name and by an alias, and of OpenFleet, is found; OpenWriter,
// OpenFleetWriter and another package's Open are not.
func TestTheOneWriterCheckFindsAPlantedOpen(t *testing.T) {
	t.Parallel()
	const imp = "example.com/skein/internal/engine/store"
	srcs := map[string]string{
		"direct.go":  "package a\nimport \"" + imp + "\"\nfunc f() { store.Open(nil, \"\") }\n",
		"alias.go":   "package a\nimport rec \"" + imp + "\"\nfunc f() { rec.Open(nil, \"\") }\n",
		"writer.go":  "package a\nimport \"" + imp + "\"\nfunc f() { store.OpenWriter(nil, \"\"); store.OpenFleetWriter(nil, d, \"acme\") }\n",
		"fleet.go":   "package a\nimport \"" + imp + "\"\nfunc f() { store.OpenFleet(nil, d, \"acme\") }\n",
		"another.go": "package a\nimport \"os\"\nfunc f() { os.Open(\"\") }\n",
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range []string{"alias.go", "another.go", "direct.go", "fleet.go", "writer.go"} {
		f, err := parser.ParseFile(fset, name, srcs[name], parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	got := storeOpens(fset, files, imp)
	if len(got) != 3 || !strings.HasPrefix(got[0], "alias.go:3:") || !strings.Contains(got[0], "rec.Open") || !strings.HasPrefix(got[1], "direct.go:3:") ||
		!strings.HasPrefix(got[2], "fleet.go:3:") || !strings.Contains(got[2], "store.OpenFleetWriter") {
		t.Errorf("found %q, want alias.go's and direct.go's Open and fleet.go's OpenFleet alone", got)
	}
}
