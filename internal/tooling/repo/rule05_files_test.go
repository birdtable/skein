package repo

// Hard rule 5: each of skein's files has one writer package. The
// spool is written by internal/facts/spool alone, the ledger by
// internal/facts/ledger alone, and the roster's config files (skein.toml,
// kinds/, agents/ and machine.toml) by one package: internal/cli/cmd. The check reads every shipped Go file and finds each
// write, os.WriteFile, os.Create, os.OpenFile with a flag that writes,
// os.Rename's destination and go-files' write.File, whose path is built,
// in the same function, from one of a file's helpers (spool.Dir, ledger.Path,
// config.AgentsDir and the rest), or is a command's Options.File, the
// roster a command edits. A write by any other package fails, naming it.
// A path handed in through a parameter is not followed: the check sees a
// write where its path is made.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 5, Name: "each of skein's files has one writer package", Holds: rule05Holds, Planted: rule05Planted})
}

// An ownedFile is one of the files rule 5 gives a writer: its name as a
// fault says it, its one writer, and the helpers a path to it is built from,
// by package below the module.
type ownedFile struct {
	name, owner string
	helpers     map[string][]string
	options     bool // a command's Options.File is this file
}

// rule05Files are the owned files and their writers.
var rule05Files = []ownedFile{
	{name: "the spool", owner: "internal/facts/spool",
		helpers: map[string][]string{"internal/facts/spool": {"Dir", "Day", "SaltPath", "BlobsOf"}}},
	{name: "the ledger", owner: "internal/facts/ledger",
		helpers: map[string][]string{"internal/facts/ledger": {"Path"}}},
	// the roster's interim writer: the commands write it today. This fails
	// closed: when the writes move into edit.Save, this test reds until
	// that change makes this owner internal/facts/roster/edit
	{name: "the roster's config files", owner: "internal/cli/cmd", options: true,
		helpers: map[string][]string{"internal/config": {"AgentsDir", "KindsDir"}, "internal/formation": {"FileName"}, "internal/machine": {"ConfigPath"}}},
}

const filesWrite = "github.com/birdtable/go-files/write"

// writeFlags are the OpenFile flags that write.
var writeFlags = []string{"O_WRONLY", "O_RDWR", "O_APPEND", "O_CREATE", "O_TRUNC"}

// rule05Faults is what files, a path below the module to its source, break
// of rule 5: each write to an owned file by a package that is not its writer.
func rule05Faults(files map[string][]byte) []string {
	var out []string
	for rel, src := range files {
		pkg := path.Dir(rel)
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: %v", rel, err))
			continue
		}
		names := map[string]string{} // a local package name to its import path
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // a parsed import's path is quoted
			n := path.Base(p)
			if im.Name != nil {
				n = im.Name.Name
			}
			names[n] = p
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			for _, w := range writesIn(fn, names, pkg) {
				for _, of := range rule05Files {
					if w.kinds[of.name] && of.owner != pkg {
						out = append(out, fmt.Sprintf("%s:%d: %s writes %s (%s), whose one writer is %s (hard rule 5)",
							rel, fset.Position(w.at).Line, pkg, of.name, w.call, of.owner))
					}
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// A write is one call that writes a file, what it writes, and where.
type write struct {
	call  string
	at    token.Pos
	kinds map[string]bool
}

// writesIn are fn's writes, each with the owned files its path is built
// from in fn, a function of package pkg, where a helper of pkg's own is
// named without its package.
func writesIn(fn *ast.FuncDecl, names map[string]string, pkg string) []write {
	tr := &tracer{names: names, pkg: pkg, options: optionsParams(fn), tainted: map[string]map[string]bool{}}
	tr.taint(fn.Body)
	var out []write
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok {
			if call, arg := writeArg(c, names); arg >= 0 {
				if k := tr.kinds(c.Args[arg]); len(k) > 0 {
					out = append(out, write{call: call, at: c.Pos(), kinds: k})
				}
			}
		}
		return true
	})
	return out
}

// optionsParams are fn's parameters of a type named …Options: a command's
// options, whose File is the roster it edits.
func optionsParams(fn *ast.FuncDecl) map[string]bool {
	out := map[string]bool{}
	for _, p := range fn.Type.Params.List {
		t := p.Type
		if s, ok := t.(*ast.StarExpr); ok {
			t = s.X
		}
		if id, ok := t.(*ast.Ident); ok && strings.HasSuffix(id.Name, "Options") {
			for _, n := range p.Names {
				out[n.Name] = true
			}
		}
	}
	return out
}

// writeArg is the call c as written, and which of its arguments is the path
// it writes, -1 for a call that writes no file.
func writeArg(c *ast.CallExpr, names map[string]string) (string, int) {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", -1
	}
	x, ok := s.X.(*ast.Ident)
	if !ok {
		return "", -1
	}
	arg := -1
	switch p, f := names[x.Name], s.Sel.Name; {
	case p == "os" && (f == "WriteFile" || f == "Create"):
		arg = 0
	case p == "os" && f == "OpenFile" && len(c.Args) > 1 && writes(c.Args[1]):
		arg = 0
	case p == "os" && f == "Rename":
		arg = 1
	case p == filesWrite && f == "File":
		arg = 0
	}
	if arg >= len(c.Args) {
		arg = -1
	}
	return x.Name + "." + s.Sel.Name, arg
}

// A tracer knows which of a function's local names hold a path to an owned
// file.
type tracer struct {
	names   map[string]string // a local package name to its import path
	pkg     string            // the function's package
	options map[string]bool   // its parameters that are a command's options
	tainted map[string]map[string]bool
}

// kinds are the owned files e's path is built from.
func (tr *tracer) kinds(e ast.Expr) map[string]bool {
	k := map[string]bool{}
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			tr.selector(n, k)
		case *ast.Ident:
			for kind := range tr.tainted[n.Name] {
				k[kind] = true
			}
			for _, of := range rule05Files {
				if slices.Contains(of.helpers[tr.pkg], n.Name) {
					k[of.name] = true
				}
			}
		}
		return true
	})
	return k
}

// selector adds to k the owned file a pkg.Helper or an options.File names.
func (tr *tracer) selector(n *ast.SelectorExpr, k map[string]bool) {
	x, ok := n.X.(*ast.Ident)
	if !ok {
		return
	}
	for _, of := range rule05Files {
		if p, ok := tr.names[x.Name]; ok {
			for hp, hs := range of.helpers {
				if p == strings.TrimSuffix(surfaceModule, "/")+"/"+hp && slices.Contains(hs, n.Sel.Name) {
					k[of.name] = true
				}
			}
		}
		if of.options && tr.options[x.Name] && n.Sel.Name == "File" {
			k[of.name] = true
		}
	}
}

// taint marks each local name assigned a path to an owned file in body,
// through as many assignments as it takes.
func (tr *tracer) taint(body *ast.BlockStmt) {
	for changed := true; changed; {
		changed = false
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				changed = tr.mark(n.Lhs, n.Rhs) || changed
			case *ast.ValueSpec:
				lhs := make([]ast.Expr, len(n.Names))
				for i, id := range n.Names {
					lhs[i] = id
				}
				changed = tr.mark(lhs, n.Values) || changed
			}
			return true
		})
	}
}

// mark gives each name of lhs the owned files rhs is built from, and is
// whether that marked anything new.
func (tr *tracer) mark(lhs, rhs []ast.Expr) bool {
	k := map[string]bool{}
	for _, r := range rhs {
		maps.Copy(k, tr.kinds(r))
	}
	changed := false
	for _, l := range lhs {
		id, ok := l.(*ast.Ident)
		if !ok || id.Name == "_" {
			continue
		}
		for kind := range k {
			if tr.tainted[id.Name] == nil {
				tr.tainted[id.Name] = map[string]bool{}
			}
			if !tr.tainted[id.Name][kind] {
				tr.tainted[id.Name][kind], changed = true, true
			}
		}
	}
	return changed
}

// writes is whether an OpenFile flag writes: it names a flag that does, or
// is not written out, so it may.
func writes(flag ast.Expr) bool {
	named, spelled := false, false
	ast.Inspect(flag, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			spelled = true
			if slices.Contains(writeFlags, s.Sel.Name) {
				named = true
			}
		}
		return true
	})
	return named || !spelled
}

// rule05Holds is rule 5 over the code that ships: cmd and internal, not
// internal/tooling, which only the tests run.
func rule05Holds(t *testing.T) []string {
	files := map[string][]byte{}
	for rel, f := range repoTree(t) {
		if goSource(rel) && !strings.HasPrefix(rel, "internal/tooling/") {
			files[rel] = f.Data
		}
	}
	if len(files) < 100 {
		t.Fatalf("%d shipped Go files read, so this checked little", len(files))
	}
	return rule05Faults(files)
}

// rule05Planted is rule 5 over planted packages: an application that
// writes the ledger and one that writes the spool, the spool's own write,
// a read of the spool, and a command's write of its roster.
func rule05Planted(*testing.T) []string {
	return rule05Faults(rule05Fixture())
}

// rule05Fixture is rule05Planted's sources.
func rule05Fixture() map[string][]byte {
	const imp = `import (
	"os"
	"time"

	"github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
)

`
	return map[string][]byte{
		"internal/app/watch/notes.go": []byte("package watch\n\n" + imp + `func note() {
	p, _ := ledger.Path()
	f, _ := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
	_ = f
}
`),
		"internal/app/query/cache.go": []byte("package query\n\n" + imp + `func keep(dir string) error {
	day := spool.Day(dir, time.Now())
	return write.File(day, nil)
}

func look(dir string) {
	f, _ := os.OpenFile(spool.Day(dir, time.Now()), os.O_RDONLY, 0)
	_, _ = f, ledger.Path
}
`),
		"internal/facts/spool/append.go": []byte("package spool\n\n" + imp + `func add(dir string) {
	f, _ := os.OpenFile(spool.Day(dir, time.Now()), os.O_APPEND|os.O_WRONLY, 0o600)
	_ = f
}
`),
		"internal/cli/cmd/team.go": []byte("package cmd\n\n" + imp + `type TeamOptions struct{ File string }

func Team(o TeamOptions) error { return write.File(o.File, nil) }
`),
		"internal/app/lifecycle/team.go": []byte("package lifecycle\n\n" + imp + `type MoveOptions struct{ File string }

func Move(o MoveOptions) error { return os.WriteFile(o.File, nil, 0o600) }
`),
	}
}

// Rule 5 holds on the tree: the spool, the ledger and the
// roster's config files are each written by their one writer. Its check reds
// a ledger write planted in internal/app/watch, a spool write in
// internal/app/query and a roster write in internal/app/lifecycle, naming
// each, and passes the spool's own write, a read of the spool and a
// command's write of its roster.
//
// What it costs when this fails: two packages write one file, the second a
// writer nobody holds to the file's rules, and the file's one writer is
// a hope.
func TestRule05Files(t *testing.T) {
	for _, f := range rule05Holds(t) {
		t.Error(f)
	}
	want := []string{
		"internal/app/lifecycle/team.go:14: internal/app/lifecycle writes the roster's config files (os.WriteFile), whose one writer is internal/cli/cmd (hard rule 5)",
		"internal/app/query/cache.go:14: internal/app/query writes the spool (write.File), whose one writer is internal/facts/spool (hard rule 5)",
		"internal/app/watch/notes.go:14: internal/app/watch writes the ledger (os.OpenFile), whose one writer is internal/facts/ledger (hard rule 5)",
	}
	if got := rule05Planted(t); !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
