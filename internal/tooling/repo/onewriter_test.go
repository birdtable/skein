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

// A roleTable is a table of the record that one role's code alone writes:
// the methods that write it, the folder that role's code is in, and the
// folders of wrappers that only pass a write on.
type roleTable struct {
	table  string
	writes []string
	within string
	passes []string
}

// roleTables are the tables held to their writer's code. The store, which
// keeps each method, is outside the check.
func roleTables() []roleTable {
	return []roleTable{
		// internal/app/edges records each call across a boundary and hands
		// it on: it decides on no start
		{table: "host_queue", writes: []string{"HoldStart", "DropStart"}, within: "internal/engine/host/",
			passes: []string{"internal/app/edges/"}},
	}
}

// writesOutside is each use in files, the package at rel, of a method that
// writes a table whose role's folder rel is not in. It goes by the method's
// name, whatever it is called on.
func writesOutside(fset *token.FileSet, files []*ast.File, rel string, rows []roleTable) []string {
	var out []string
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			for _, row := range rows {
				in := func(folder string) bool { return strings.HasPrefix(rel+"/", folder) }
				if slices.Contains(row.writes, sel.Sel.Name) && !in(row.within) && !slices.ContainsFunc(row.passes, in) {
					out = append(out, fmt.Sprintf("%s writes %s with %s: only code under %s writes it", fset.Position(sel.Pos()), row.table, sel.Sel.Name, row.within))
				}
			}
			return true
		})
	}
	return out
}

// What it costs when this fails: code of another role writes the starts a
// Host holds, and the Host releases or forgets a start it did not decide on.
func TestATablesWritesStayWithItsRole(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	r := root(t)
	rows := roleTables()
	for pkg := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		if rel == storePkg {
			continue
		}
		fset, files, _ := goFiles(t, r, rel)
		for _, f := range writesOutside(fset, files, rel, rows) {
			t.Error(f)
		}
	}
	// A row naming a method the store no longer has would hold nothing.
	_, files, _ := goFiles(t, r, storePkg)
	var kept []string
	for _, f := range files {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv != nil {
				kept = append(kept, fn.Name.Name)
			}
		}
	}
	for _, row := range rows {
		for _, w := range row.writes {
			if !slices.Contains(kept, w) {
				t.Errorf("%s's row names %s, which %s does not have", row.table, w, storePkg)
			}
		}
	}
}

// The check above, against a planted write: found outside the role's folder,
// not inside it, and a read of the same table is not a write.
func TestTheRoleWriteCheckFindsAPlantedWrite(t *testing.T) {
	t.Parallel()
	const src = "package a\nfunc f(q Q) {\n\tq.HeldStarts(nil, \"\", \"\")\n\tq.DropStart(nil, \"\", \"\", \"\")\n}\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := writesOutside(fset, []*ast.File{f}, "internal/engine/orchestrator/loop", roleTables())
	if len(got) != 1 || !strings.HasPrefix(got[0], "a.go:4:") || !strings.Contains(got[0], "host_queue") {
		t.Errorf("found %q, want the DropStart on line 4 alone", got)
	}
	for _, rel := range []string{"internal/engine/host/door", "internal/app/edges"} {
		if got := writesOutside(fset, []*ast.File{f}, rel, roleTables()); len(got) != 0 {
			t.Errorf("in %s: found %q", rel, got)
		}
	}
}
