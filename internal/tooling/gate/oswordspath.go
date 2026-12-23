package main

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

// What the scan reads of paths: a separator compared with a fixed one, which is the system's name
// under another, a home set for one system alone, and a path compared with one written with /.

// object is what a name of one file stands for, as the parser alone tells it: enough here, where a
// package's own names are looked up by name, and types would take every push far past its limit.
type object = ast.Object //nolint:staticcheck // SA1019: said above

// A separatorSet is what holds this system's path separator in a package: the variables, constants
// and parameters it is given to, by object, and the package's own by name, as another file of the
// package reads them.
type separatorSet struct {
	held  map[*object]bool
	names map[string]bool
}

// separators is what holds the separator in files, one package's: each name it is assigned to, then
// each parameter a call in the package gives it to, a function's or a method's by its name, never one
// of another package. One step: what a function does with its parameter in a call of its own is not
// followed.
func separators(files []osFile) *separatorSet {
	s := &separatorSet{held: map[*object]bool{}, names: map[string]bool{}}
	funcs := map[string][]*ast.FuncDecl{}
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				funcs[x.Name.Name] = append(funcs[x.Name.Name], x)
			case *ast.AssignStmt:
				s.assigned(f, x.Lhs, x.Rhs)
			case *ast.ValueSpec:
				names := make([]ast.Expr, len(x.Names))
				for i, id := range x.Names {
					names[i] = id
				}
				s.assigned(f, names, x.Values)
			}
			return true
		})
		for name, o := range f.ast.Scope.Objects {
			if s.held[o] {
				s.names[name] = true
			}
		}
	}
	var given []*ast.Ident
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				given = append(given, s.given(f, call, funcs[calledName(call)])...)
			}
			return true
		})
	}
	for _, p := range given { // only now, so a parameter gives nothing on
		s.hold(p)
	}
	return s
}

func (s *separatorSet) hold(id *ast.Ident) {
	if id.Obj != nil {
		s.held[id.Obj] = true
	}
}

// assigned holds each of names whose value, one each, is the separator.
func (s *separatorSet) assigned(f osFile, names, values []ast.Expr) {
	if len(names) != len(values) {
		return
	}
	for i, l := range names {
		if id, ok := l.(*ast.Ident); ok && s.is(f, values[i]) {
			s.hold(id)
		}
	}
}

// given is the parameters of funcs, the package's functions of the name call calls, that call hands
// the separator to.
func (s *separatorSet) given(f osFile, call *ast.CallExpr, funcs []*ast.FuncDecl) []*ast.Ident {
	_, method := call.Fun.(*ast.SelectorExpr)
	if f.named(call.Fun) != "" {
		return nil // another package's
	}
	var out []*ast.Ident
	for i, a := range call.Args {
		if !s.is(f, a) {
			continue
		}
		for _, fn := range funcs {
			if p := param(fn, i); p != nil && method == (fn.Recv != nil) {
				out = append(out, p)
			}
		}
	}
	return out
}

// is whether e is the separator in f: filepath's or os's, one a name holds, or either converted, as
// string(filepath.Separator).
func (s *separatorSet) is(f osFile, e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return s.is(f, x.X)
	case *ast.CallExpr:
		id, ok := x.Fun.(*ast.Ident)
		return ok && len(x.Args) == 1 && (id.Name == "string" || id.Name == "rune" || id.Name == "byte") && s.is(f, x.Args[0])
	case *ast.SelectorExpr:
		name := f.named(x)
		return name == "path/filepath.Separator" || name == "os.PathSeparator" ||
			name == "path/filepath.ListSeparator" || name == "os.PathListSeparator"
	case *ast.Ident:
		if x.Obj == nil {
			return s.names[x.Name]
		}
		return s.held[x.Obj]
	}
	return false
}

// calledName is the name of the function or method call calls, "" for neither.
func calledName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

// param is fn's parameter number i, nil where it has none by a name.
func param(fn *ast.FuncDecl, i int) *ast.Ident {
	for _, f := range fn.Type.Params.List {
		if i < len(f.Names) {
			return f.Names[i]
		}
		i -= max(len(f.Names), 1)
		if i < 0 {
			return nil
		}
	}
	return nil
}

// fixed is whether e is a char or a string written in the code, or a constant that holds one.
func (r *osReader) fixed(e ast.Expr) bool {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.CHAR {
		return true
	}
	if id, ok := e.(*ast.Ident); ok {
		if v, ok := r.constant(id).(*ast.BasicLit); ok && v.Kind == token.CHAR {
			return true
		}
	}
	_, ok := r.fold(e, nil)
	return ok
}

// compared adds a hit at n where a holds the separator and b is fixed: the answer is which system
// this is. A separator that splits, joins or trims a path, or is looked for in one, says nothing of
// the system and is none.
func (r *osReader) compared(a, b ast.Expr, n ast.Node) {
	if r.pkg.seps.is(r.osFile, a) && r.fixed(b) {
		r.byMatch("compared", "separator", n)
	}
}

// separatorSwitch is compared for each case of a switch over the separator.
func (r *osReader) separatorSwitch(x *ast.SwitchStmt) {
	if x.Tag == nil {
		return
	}
	for _, s := range x.Body.List {
		if c, ok := s.(*ast.CaseClause); ok {
			for _, e := range c.List {
				r.compared(x.Tag, e, e)
				r.compared(e, x.Tag, e)
			}
		}
	}
}

// homeAlone adds a hit where fn sets a folder's variable for the process, by name or in a loop over a
// list of names, and not its twin, which the other system reads: there the code under test keeps the
// folder of whoever runs it. The table's row names the two. A child's variables, "NAME=" in a list or
// a map, are not judged: many a map is clitest's, which gives the twin itself.
func (r *osReader) homeAlone(fn *ast.FuncDecl) {
	if fn.Body == nil || !r.test() {
		return
	}
	set := map[string]ast.Node{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if calledName(x) == "Setenv" && len(x.Args) == 2 {
				if s, ok := r.fold(x.Args[0], nil); ok {
					set[s] = x
				}
			}
		case *ast.RangeStmt:
			for _, s := range r.setInTurn(x) {
				set[s] = x
			}
		}
		return true
	})
	for _, w := range r.table {
		if home, twin, ok := strings.Cut(w.word, " "); ok && w.match == "home" && set[home] != nil && set[twin] == nil {
			r.add(w, set[home], home)
		}
	}
}

// setInTurn is the names a loop over a list written in the code sets, each in its turn: the list's
// values or its keys, whichever the loop hands to Setenv.
func (r *osReader) setInTurn(x *ast.RangeStmt) []string {
	list, ok := x.X.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	sets := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		found := false
		ast.Inspect(x.Body, func(n ast.Node) bool {
			if call, is := n.(*ast.CallExpr); is && ok && calledName(call) == "Setenv" && len(call.Args) == 2 {
				a, is := call.Args[0].(*ast.Ident)
				found = found || is && a.Obj != nil && a.Obj == id.Obj
			}
			return true
		})
		return found
	}
	keys, values := sets(x.Key), sets(x.Value)
	var out []string
	for _, e := range list.Elts {
		kv, pair := e.(*ast.KeyValueExpr)
		if pair && keys {
			e = kv.Key
		} else if pair {
			e = kv.Value
		}
		if s, ok := r.fold(e, nil); ok && (keys && pair || values) {
			out = append(out, s)
		}
	}
	return out
}

// test is whether the file is a test's, where homeAlone and slashPath look.
func (r *osReader) test() bool { return strings.HasSuffix(r.rel, "_test.go") }

// slashed is a path of two names or more joined by /, rooted or not. pathName is the end of a name
// that holds a path.
var (
	slashed  = regexp.MustCompile(`^/?[\w.-]+(/[\w.-]+)+$`)
	pathName = regexp.MustCompile(`(?i)(path|dir|folder|file)s?$`)
)

// slashPath adds a hit at n where a, a path as this system writes it, is compared with b, one
// written with /: on Windows the two are never the same. A path filepath.ToSlash gave is none.
func (r *osReader) slashPath(a, b ast.Expr, n ast.Node) {
	if s, ok := r.fold(b, nil); ok && r.test() && slashed.MatchString(s) && r.systemPath(a) {
		r.byMatch("slash", "/", n)
	}
}

// slashCall is slashPath for the calls that compare the ends of two strings.
func (r *osReader) slashCall(x *ast.CallExpr) {
	switch name := r.named(x.Fun); {
	case len(x.Args) == 2 && (name == "strings.HasSuffix" || name == "strings.HasPrefix"):
		r.slashPath(x.Args[0], x.Args[1], x)
	}
}

// systemPath is whether e is a path as this system writes it, as far as the text says: what a call
// of filepath's gave, but ToSlash, or a variable or a field named for a path.
func (r *osReader) systemPath(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return r.systemPath(x.X)
	case *ast.IndexExpr:
		return r.systemPath(x.X)
	case *ast.CallExpr:
		name := r.named(x.Fun)
		return strings.HasPrefix(name, "path/filepath.") && name != "path/filepath.ToSlash"
	case *ast.SelectorExpr:
		if in, ok := x.X.(*ast.SelectorExpr); ok && in.Sel.Name == "URL" {
			return false // a URL's path is written with / on every system
		}
		return pathName.MatchString(x.Sel.Name)
	case *ast.Ident:
		return pathName.MatchString(x.Name)
	}
	return false
}
