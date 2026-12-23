package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// notActedOn are the fields of roster.Effective that no code outside domain/roster reads, each with
// why. A field read after all is a fault too, so no row outlives its reason.
var notActedOn = map[string]string{ //nolint:gochecknoglobals // the test's table, read only
	"ContextMax": "the roster holds Context under it as it resolves the agent, and Context is what is read",
	"MCPDeny":    "the roster takes its names out of MCP as it resolves the agent, and MCP is what is read",
	"Record":     "read off the roster itself, one for every agent; here for the config's hash",
	"Schema":     "the roster's own check, as it decodes a config kept by another version",
	"Skein":      "nothing holds the skein that runs to the version a project pins: it is asked for, kept and hashed",
	"Start":      "the tree puts it on the roster's agent, whose OnDemand is what is read",
}

// wholesale are Effective's methods that take every field alike, to copy, to write or to compare
// one: a field only they read changes nothing a session does.
var wholesale = []string{"Clone", "DiffKey", "Digested", "Encode"} //nolint:gochecknoglobals // read only

// effectiveReads are the fields of roster.Effective the code outside domain/roster reads, by the
// first place that does: off a value declared as one, handed back by a call that gives one, or held
// in a field called Effective. A method of Effective's called there reads what its body reads. A
// value it can't follow is no read, so the test it serves fails and never passes for it.
func effectiveReads(code map[string][]byte) (map[string]string, error) {
	files, fset := map[string]*ast.File{}, token.NewFileSet()
	for rel, src := range code {
		f, err := parser.ParseFile(fset, rel, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files[rel] = f
	}
	gives, methods := map[string]bool{}, map[string][]string{}
	for rel, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if r := fn.Type.Results; r != nil && len(r.List) > 0 && isEffective(r.List[0].Type) {
				gives[fn.Name.Name] = true
			}
			if path.Dir(rel) == rosterPkg && fn.Recv != nil && isEffective(fn.Recv.List[0].Type) {
				s := effectiveScan{held: map[string]bool{}}
				s.fn(fn)
				methods[fn.Name.Name] = slices.Collect(maps.Keys(s.read))
			}
		}
	}
	out := map[string]string{}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		if path.Dir(rel) == rosterPkg || strings.HasPrefix(rel, "internal/tooling/") {
			continue
		}
		for _, d := range files[rel].Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			s := effectiveScan{held: map[string]bool{}, gives: gives}
			s.fn(fn)
			for name, at := range s.read {
				reads := []string{name}
				if of, ok := methods[name]; ok {
					reads = of
					if slices.Contains(wholesale, name) {
						reads = nil
					}
				}
				for _, r := range reads {
					if _, ok := out[r]; !ok {
						out[r] = fset.Position(at).String()
					}
				}
			}
		}
	}
	return out, nil
}

// isEffective is whether the type e is roster.Effective, a pointer to one or a slice of them.
func isEffective(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.StarExpr:
		return isEffective(x.X)
	case *ast.ArrayType:
		return isEffective(x.Elt)
	case *ast.Ident:
		return x.Name == "Effective"
	case *ast.SelectorExpr:
		return x.Sel.Name == "Effective"
	}
	return false
}

// An effectiveScan reads one function: held are the names that hold an Effective, gives the
// functions that hand one back, and read the names selected on one, with the first place.
type effectiveScan struct {
	held, gives map[string]bool
	read        map[string]token.Pos
}

func (s *effectiveScan) fn(fn *ast.FuncDecl) {
	s.read = map[string]token.Pos{}
	for _, l := range []*ast.FieldList{fn.Recv, fn.Type.Params, fn.Type.Results} {
		s.fields(l)
	}
	if fn.Body == nil {
		return
	}
	set := map[ast.Expr]bool{} // a field written is not one read
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			s.fields(x.Type.Params)
		case *ast.ValueSpec:
			for i, name := range x.Names {
				if x.Type != nil && isEffective(x.Type) || i < len(x.Values) && s.is(x.Values[i]) {
					s.held[name.Name] = true
				}
			}
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				if x.Tok == token.ASSIGN {
					set[l] = true
				}
				if id, ok := l.(*ast.Ident); ok && i < len(x.Rhs) && s.is(x.Rhs[i]) {
					s.held[id.Name] = true
				}
			}
		case *ast.RangeStmt:
			if id, ok := x.Value.(*ast.Ident); ok && s.is(x.X) {
				s.held[id.Name] = true
			}
		case *ast.SelectorExpr:
			if _, seen := s.read[x.Sel.Name]; !seen && !set[x] && s.is(x.X) {
				s.read[x.Sel.Name] = x.Sel.Pos()
			}
		}
		return true
	})
}

func (s *effectiveScan) fields(l *ast.FieldList) {
	if l == nil {
		return
	}
	for _, f := range l.List {
		for _, name := range f.Names {
			if isEffective(f.Type) {
				s.held[name.Name] = true
			}
		}
	}
}

// is is whether e is an Effective, or several.
func (s *effectiveScan) is(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return s.is(x.X)
	case *ast.StarExpr:
		return s.is(x.X)
	case *ast.UnaryExpr:
		return s.is(x.X)
	case *ast.IndexExpr:
		return s.is(x.X)
	case *ast.Ident:
		return s.held[x.Name]
	case *ast.SelectorExpr:
		return x.Sel.Name == "Effective"
	case *ast.CompositeLit:
		return x.Type != nil && isEffective(x.Type)
	case *ast.CallExpr:
		switch f := x.Fun.(type) {
		case *ast.Ident:
			return s.gives[f.Name]
		case *ast.SelectorExpr:
			return s.gives[f.Sel.Name]
		}
	}
	return false
}

// effectiveFaults are the fields of v, an Effective, that nothing in read reads and rows does not
// name, and the rows that no longer hold.
func effectiveFaults(v any, read, rows map[string]string) []string {
	var out []string
	fields := map[string]bool{}
	for f := range reflect.TypeOf(v).Fields() {
		fields[f.Name] = true
		at, ok := read[f.Name]
		_, named := rows[f.Name]
		switch {
		case !ok && !named:
			out = append(out, f.Name+" is read by nothing outside "+rosterPkg+": act on it, or name it in notActedOn with why")
		case ok && named:
			out = append(out, f.Name+" is read at "+at+": take its row out of notActedOn")
		}
	}
	for name := range rows {
		if !fields[name] {
			out = append(out, name+" is no field of Effective: take its row out of notActedOn")
		}
	}
	slices.Sort(out)
	return out
}

// A setting skein resolves, hashes and shows is one it acts on, or one this test's table says it
// does not.
//
// What it costs when this fails: a person sets a key, config show prints it back, a change to it
// asks for a restart, and nothing in skein ever reads it.
func TestEveryEffectiveFieldIsReadOrNamed(t *testing.T) {
	t.Parallel()
	read, err := effectiveReads(goCode(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range effectiveFaults(roster.Effective{}, read, notActedOn) {
		t.Error(f)
	}
}

// A new field nothing reads is named, and so is a row whose field is read or gone. A read is found
// off a parameter, a call's answer, a field called Effective and a method; a field that is only
// written, or that another type has too, is not one.
func TestTheEffectiveScanFindsAFieldNothingReads(t *testing.T) {
	t.Parallel()
	code := map[string][]byte{
		rosterPkg + "/effective.go": []byte("package roster\nfunc (e Effective) Share() int { return e.Warn }\nfunc (e Effective) Clone() Effective { e.Foo = e.Foo; return e }\nfunc (t *Tree) Resolve(n string) (Effective, error) { return Effective{}, nil }\n"),
		"internal/plan/plant.go": []byte(`package plan
func f(e roster.Effective, a Agent, s spec.Session) {
	e.Written = 1
	r, _ := t.Resolve("hub")
	_, _, _, _, _ = e.Param, r.Call, a.Effective.Field, r.Share(), s.Foo
	_ = e.Clone()
}
`),
	}
	read, err := effectiveReads(code)
	if err != nil {
		t.Fatal(err)
	}
	type planted struct{ Param, Call, Field, Warn, Written, Foo, Named int }
	got := effectiveFaults(planted{}, read, map[string]string{"Named": "why", "Param": "why", "Gone": "why"})
	want := []string{
		"Foo is read by nothing outside " + rosterPkg + ": act on it, or name it in notActedOn with why",
		"Gone is no field of Effective: take its row out of notActedOn",
		"Param is read at internal/plan/plant.go:5:20: take its row out of notActedOn",
		"Written is read by nothing outside " + rosterPkg + ": act on it, or name it in notActedOn with why",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
