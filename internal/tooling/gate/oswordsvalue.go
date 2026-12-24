package main

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// A value that stands for a system is its name under another: the login service's kind, whose paths a
// line holds, a library's constant that differs by system. Comparing one asks which system this is,
// and what holds the answer is asked the same each time it is read.

// matchAnswer is the table's word for a reading of such a name.
const matchAnswer = "answer"

// An answerSet is what holds such an answer in a package: its variables, by object, and its own
// variables and functions by name, as another file of the package reads them.
type answerSet struct {
	held  map[*object]bool
	names map[string]bool
}

// answers is the names of files, one package's, that are given a comparison of a system's value, and
// the functions that return one. One step: a name given another such name is not followed, and its
// reading is a hit already. Nor is a field, nor a name of another package.
func answers(table []osWord, p *osPackage) *answerSet {
	s := &answerSet{held: map[*object]bool{}, names: map[string]bool{}}
	if !slices.ContainsFunc(table, func(w osWord) bool { return w.match == matchAnswer }) {
		return s
	}
	for _, f := range p.files {
		r := &osReader{table: table, osFile: f, pkg: p}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			s.node(r, n)
			return true
		})
		for name, o := range f.ast.Scope.Objects {
			if s.held[o] {
				s.names[name] = true
			}
		}
	}
	return s
}

// node holds the names n gives an answer to.
func (s *answerSet) node(r *osReader, n ast.Node) {
	switch x := n.(type) {
	case *ast.AssignStmt:
		s.given(r, x.Lhs, x.Rhs)
	case *ast.ValueSpec:
		names := make([]ast.Expr, len(x.Names))
		for i, id := range x.Names {
			names[i] = id
		}
		s.given(r, names, x.Values)
	case *ast.FuncDecl:
		if x.Recv != nil || x.Body == nil || len(x.Body.List) != 1 {
			return
		}
		if ret, ok := x.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 && r.asksSystem(ret.Results[0]) {
			s.held[x.Name.Obj], s.names[x.Name.Name] = true, true
		}
	}
}

// given holds each of names whose value, one each, asks which system this is.
func (s *answerSet) given(r *osReader, names, values []ast.Expr) {
	if len(names) != len(values) {
		return
	}
	for i, l := range names {
		id, ok := l.(*ast.Ident)
		switch {
		case !ok || id.Name == "_" || !r.asksSystem(values[i]):
		case id.Obj != nil:
			s.held[id.Obj] = true
		default: // another file of the package declares it
			s.names[id.Name] = true
		}
	}
}

// asksSystem is whether e compares a value that stands for a system, alone or as a part of a longer
// condition.
func (r *osReader) asksSystem(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return r.asksSystem(x.X)
	case *ast.UnaryExpr:
		return x.Op == token.NOT && r.asksSystem(x.X)
	case *ast.BinaryExpr:
		switch x.Op { //nolint:exhaustive // no other operator joins or makes a condition of a system
		case token.LAND, token.LOR:
			return r.asksSystem(x.X) || r.asksSystem(x.Y)
		case token.EQL, token.NEQ:
			return r.systemValue(x.X, x.Y) || r.systemValue(x.Y, x.X)
		}
	}
	return false
}

// systemValue is whether a, compared with b, stands for a system: a value of the table's, the system's
// name as Go has it, or, where b is fixed, a separator or a constant that differs by system.
func (r *osReader) systemValue(a, b ast.Expr) bool {
	name, last := r.named(a), ""
	switch x := a.(type) {
	case *ast.Ident:
		last = x.Name
	case *ast.SelectorExpr:
		last = x.Sel.Name
	}
	for _, w := range r.table {
		switch {
		case w.match == "name" && w.kind == "value" && w.word == last,
			w.match == "selector" && strings.HasPrefix(w.word, "runtime.GO") && w.word == name,
			w.match == "against" && w.word == name && r.fixed(b):
			return true
		}
	}
	return r.pkg.seps.is(r.osFile, a) && r.fixed(b)
}

// against adds a hit at n where a is a library's constant that differs by system and b is fixed.
func (r *osReader) against(a, b ast.Expr, n ast.Node) {
	if name := r.named(a); name != "" && r.fixed(b) {
		r.byMatch("against", name, n)
	}
}

// answer adds a hit where id reads, or sets by hand, a name that holds which system this is. The name
// is no hit where it is declared or given the comparison, which is one itself.
func (r *osReader) answer(id *ast.Ident) {
	held := r.pkg.answers
	if id.Obj == nil && !held.names[id.Name] || id.Obj != nil && !held.held[id.Obj] {
		return
	}
	for _, w := range r.table {
		if w.match == matchAnswer {
			r.add(w, id, id.Name)
		}
	}
}

// answersIn is answer for the names n reads, those it declares, gives the comparison or uses for a
// field left out.
func (r *osReader) answersIn(n ast.Node) {
	switch x := n.(type) {
	case *ast.SelectorExpr:
		r.quiet[x.Sel] = true
	case *ast.KeyValueExpr:
		if id, ok := x.Key.(*ast.Ident); ok { // the parser takes a field for a variable of its name
			r.quiet[id] = true
		}
	case *ast.FuncDecl:
		r.quiet[x.Name] = true
	case *ast.ValueSpec:
		for _, id := range x.Names {
			r.quiet[id] = true
		}
	case *ast.AssignStmt:
		for i, l := range x.Lhs {
			if id, ok := l.(*ast.Ident); ok && len(x.Lhs) == len(x.Rhs) && r.asksSystem(x.Rhs[i]) {
				r.quiet[id] = true
			}
		}
	case *ast.Ident:
		if !r.quiet[x] {
			r.answer(x)
		}
	}
}
