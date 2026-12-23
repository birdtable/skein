package repo

// One reader per setting: domain/roster takes skein.toml's and machine.toml's tables from their
// Doc by its structs' toml tags, and facts/roster/read takes from the file's tree what
// domain/roster hands on. A key both take is a key two checks can judge apart.

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

const (
	rosterPkg   = "internal/domain/roster"
	readPkg     = "internal/facts/roster/read"
	skeinModule = "github.com/birdtable/skein/"
)

// readTwice are the tables two packages read, each with its reason. One that is read once again
// is a fault too, so no row outlives its reason.
var readTwice = map[string]string{ //nolint:gochecknoglobals // the test's table, read only
	"gate":               "the push gate's reader refuses the two keys that moved to rules.irreversible, as the roster's check does",
	"guards":             "nothing calls the second reader, and it holds the only check on scratch_warn_bytes and scratch_warn_files",
	"lanes":              "nothing calls the second reader, and it holds the only check that a lane names the roster's agents",
	"rules.irreversible": "the push gate reads the table from the file itself, so it refuses where the table can't be read; the roster's check only judges its tags",
	"runtime":            "nothing calls the second reader but its tests and a fuzz target, and those only grow",
}

// sections are the tables of a file read into v and the keys domain/roster takes from each, by the
// table's path ("" for the top level). A table kept as it is written is handed on: it is in handed
// by its path, with the field that keeps it.
func sections(v any) (taken map[string][]string, handed map[string]string) {
	taken, handed = map[string][]string{}, map[string]string{}
	var walk func(t reflect.Type, at string)
	walk = func(t reflect.Type, at string) {
		for f := range t.Fields() {
			key, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
			if key == "" || key == "-" {
				continue
			}
			sub, ft := strings.TrimPrefix(at+"."+key, "."), f.Type
			for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice || ft.Kind() == reflect.Map {
				ft = ft.Elem()
			}
			switch {
			case ft.Kind() == reflect.Interface:
				handed[sub] = f.Name
			case ft.Kind() == reflect.Struct && tagged(ft):
				walk(ft, sub)
			default:
				taken[at] = append(taken[at], key)
			}
		}
	}
	walk(reflect.TypeOf(v), "")
	return taken, handed
}

// tagged is whether t is a table of its own: a struct with a toml tag.
func tagged(t reflect.Type) bool {
	for f := range t.Fields() {
		if f.Tag.Get("toml") != "" {
			return true
		}
	}
	return false
}

// A rawRead is one table a file of code takes from a TOML tree by name, and the keys it names in it.
type rawRead struct {
	file, table string
	keys        []string
}

// rawReads are the tables src, the code at rel, indexes a tree by: m["rules"], a constant or a
// variable that holds the name, a Doc's Get("rules"), a table of one of those, and a struct's toml
// tag, but for domain/roster's, which sections reads. tables are the names a file's top level may hold, and consts the package's string constants.
func rawReads(rel string, src []byte, tables []string, consts map[string]string) ([]rawRead, error) {
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	var keys []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok {
			ast.Inspect(d, func(n ast.Node) bool {
				if fd, ok := n.(*ast.Field); ok && fd.Tag != nil && path.Dir(rel) != rosterPkg {
					if tag, err := strconv.Unquote(fd.Tag.Value); err == nil {
						key, _, _ := strings.Cut(reflect.StructTag(tag).Get("toml"), ",")
						keys = append(keys, key)
						if slices.Contains(tables, key) {
							found[key] = true
						}
					}
				}
				return true
			})
			continue
		}
		if fn.Body == nil {
			continue
		}
		s := tomlScan{tables: tables, consts: consts, vars: map[string][]string{}, held: map[string][]string{}}
		s.body(fn.Body)
		maps.Copy(found, s.found)
		keys = append(keys, s.keys...)
	}
	var out []rawRead
	for _, at := range slices.Sorted(maps.Keys(found)) {
		// m["rules"] on the way to rules["irreversible"] is no read of [rules]
		if !slices.ContainsFunc(slices.Collect(maps.Keys(found)), func(o string) bool { return strings.HasPrefix(o, at+".") }) {
			out = append(out, rawRead{rel, at, keys})
		}
	}
	return out, nil
}

// A tomlScan reads one function: vars are the variables that hold a name, held those that hold a
// table, by its path.
type tomlScan struct {
	tables []string
	consts map[string]string
	vars   map[string][]string
	held   map[string][]string
	found  map[string]bool
	keys   []string
}

func (s *tomlScan) body(b ast.Node) {
	s.found = map[string]bool{}
	ast.Inspect(b, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for i, r := range x.Rhs {
				if i >= len(x.Lhs) {
					break
				}
				id, ok := x.Lhs[i].(*ast.Ident)
				if !ok {
					continue
				}
				s.vars[id.Name] = append(s.vars[id.Name], s.text(r)...)
				s.held[id.Name] = append(s.held[id.Name], s.table(r)...)
			}
		case *ast.CaseClause:
			for _, e := range x.List {
				s.keys = append(s.keys, s.text(e)...)
			}
		case *ast.IndexExpr:
			at := s.table(x)
			for _, a := range at {
				s.found[a] = true
			}
			if len(at) == 0 {
				s.keys = append(s.keys, s.text(x.Index)...)
			}
		case *ast.CallExpr:
			for _, a := range s.table(x) {
				s.found[a] = true
			}
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Get" && len(x.Args) == 1 {
				s.keys = append(s.keys, s.text(x.Args[0])...) // a Doc's key
			}
			// list(t, "tags"): a helper handed a table and a key of it
			if slices.ContainsFunc(x.Args, func(a ast.Expr) bool { return len(s.table(a)) > 0 }) {
				for _, a := range x.Args {
					s.keys = append(s.keys, s.text(a)...)
				}
			}
		}
		return true
	})
}

// text is each string e may stand for: a literal, a constant, or what a variable was set to.
func (s *tomlScan) text(e ast.Expr) []string {
	name := ""
	switch x := e.(type) {
	case *ast.BasicLit:
		if v, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
			return []string{v}
		}
		return nil
	case *ast.Ident:
		if v := s.vars[x.Name]; len(v) > 0 {
			return v
		}
		name = x.Name
	case *ast.SelectorExpr:
		name = x.Sel.Name
	}
	if v, ok := s.consts[name]; ok {
		return []string{v}
	}
	return nil
}

// table is the path of each table e may take from a tree, none where it takes none.
func (s *tomlScan) table(e ast.Expr) []string {
	switch x := e.(type) {
	case *ast.TypeAssertExpr:
		return s.table(x.X)
	case *ast.ParenExpr:
		return s.table(x.X)
	case *ast.Ident:
		return s.held[x.Name]
	case *ast.IndexExpr:
		if sel, ok := x.X.(*ast.SelectorExpr); ok && slices.Contains([]string{"Headers", "Keys", "Tables"}, sel.Sel.Name) {
			return nil // tomllines.Lines: where a key is, not what it holds
		}
		in := s.table(x.X)
		if len(in) == 0 {
			return s.top(x.Index)
		}
		var out []string
		for _, at := range in {
			for _, k := range s.text(x.Index) {
				out = append(out, at+"."+k)
			}
		}
		return out
	case *ast.CallExpr:
		switch fn := x.Fun.(type) {
		case *ast.SelectorExpr: // a Doc's table: Get("rules")
			if fn.Sel.Name == "Get" && len(x.Args) == 1 {
				return s.top(x.Args[0])
			}
		case *ast.Ident: // domain/roster's own: table(m, "defaults")
			if fn.Name == "table" && len(x.Args) == 2 {
				return s.top(x.Args[1])
			}
		}
	}
	return nil
}

// top is what e stands for that a file's top level may hold.
func (s *tomlScan) top(e ast.Expr) []string {
	return slices.DeleteFunc(slices.Clone(s.text(e)), func(k string) bool { return !slices.Contains(s.tables, k) })
}

// inPackage is whether rel is a file of the package at pkg itself, not of one below it.
func inPackage(rel, pkg string) bool {
	in, err := path.Match(pkg+"/*", rel)
	return err == nil && in
}

// opensTOML is whether src, in the package dir, can hold a TOML tree: by what it imports.
func opensTOML(dir string, src []byte) bool {
	switch dir {
	case readPkg:
		return true
	case "internal/adapters/runtime/codex": // its config.toml is codex's own
		return false
	}
	return slices.ContainsFunc([]string{skeinModule + "internal/kernel/tomllines", skeinModule + readPkg, "github.com/pelletier/go-toml/v2"},
		func(p string) bool { return bytes.Contains(src, []byte(strconv.Quote(p))) })
}

// readFaults are the keys code reads that domain/roster reads too, but for those of a table readTwice
// names, the names there that no longer need to be, and the tables handed on that code, or roster's own by the field that keeps them, reads
// in no place or in more than one.
func readFaults(code map[string][]byte, files ...any) ([]string, error) {
	taken, handed := map[string][]string{}, map[string]string{}
	for _, v := range files {
		t, h := sections(v)
		for at, keys := range t {
			taken[at] = append(taken[at], keys...)
		}
		maps.Copy(handed, h)
	}
	var tables []string
	for at := range taken {
		top, _, _ := strings.Cut(at, ".")
		tables = append(tables, top)
	}
	tables = append(append(tables, taken[""]...), slices.Collect(maps.Keys(handed))...)
	tables = slices.DeleteFunc(tables, func(s string) bool { return s == "" })

	consts := map[string]string{}
	for rel, src := range code {
		if path.Dir(rel) == readPkg {
			if err := stringConsts(rel, src, consts); err != nil {
				return nil, err
			}
		}
	}
	var out []string
	twice := map[string]bool{} // the rows of readTwice that hold
	fault := func(table, key string, by ...string) {
		if _, ok := readTwice[table]; ok {
			twice[table] = true
			return
		}
		out = append(out, key+" is read by "+strings.Join(by, " and by "))
	}
	readers := map[string][]string{}
	for _, rel := range slices.Sorted(maps.Keys(code)) {
		dir := path.Dir(rel)
		ofRoster := inPackage(rel, rosterPkg)
		if !ofRoster && !opensTOML(dir, code[rel]) {
			continue
		}
		reads, err := rawReads(rel, code[rel], tables, consts)
		if err != nil {
			return nil, err
		}
		if ofRoster { // its structs' keys are taken; what it reads by name is a table handed on
			for at, field := range handed {
				byName := slices.ContainsFunc(reads, func(r rawRead) bool { return r.table == at })
				if (byName || bytes.Contains(code[rel], []byte("."+field+"."))) && !slices.Contains(readers[at], dir) {
					readers[at] = append(readers[at], dir)
				}
			}
			continue
		}
		for _, r := range reads {
			// t["tags"] of a table t reads the key, not a table called tags
			if i := strings.LastIndex(r.table, "."); i > 0 && slices.Contains(taken[r.table[:i]], r.table[i+1:]) {
				fault(r.table[:i], r.table, rosterPkg, rel)
				continue
			}
			if _, ok := handed[r.table]; ok {
				readers[r.table] = append(readers[r.table], rel)
				continue
			}
			if slices.Contains(taken[""], r.table) { // a key, or a table whose names are a person's own
				fault(r.table, r.table, rosterPkg, rel)
				continue
			}
			for _, k := range taken[r.table] {
				if k != "name" && slices.Contains(r.keys, k) { // a name says which table it is
					fault(r.table, r.table+"."+k, rosterPkg, rel)
				}
			}
		}
	}
	for at := range handed {
		switch by := readers[at]; len(by) {
		case 0:
			out = append(out, at+" is read by nothing")
		case 1:
		default:
			fault(at, at, by...)
		}
	}
	for table := range readTwice {
		if !twice[table] {
			out = append(out, table+" is read once now: take its row out of readTwice")
		}
	}
	slices.Sort(out)
	return out, nil
}

// stringConsts puts src's string constants in consts.
func stringConsts(rel string, src []byte, consts map[string]string) error {
	f, err := parser.ParseFile(token.NewFileSet(), rel, src, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, sp := range g.Specs {
			v, ok := sp.(*ast.ValueSpec)
			for i := range v.Names {
				if ok && i < len(v.Values) {
					if lit, isLit := v.Values[i].(*ast.BasicLit); isLit && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil {
							consts[v.Names[i].Name] = s
						}
					}
				}
			}
		}
	}
	return nil
}

// goCode is the Go that ships, by path.
func goCode(t *testing.T) map[string][]byte {
	t.Helper()
	code, tree := map[string][]byte{}, repoTree(t)
	for _, rel := range filesIn(t, goSource) {
		code[rel] = tree[rel].Data
	}
	if len(code) < 100 {
		t.Fatalf("%d Go files read: the walk missed the tree", len(code))
	}
	return code
}

// What it costs when this fails: two packages read one key, each with its own check and default,
// and a roster one of them takes is refused, or read as something else, by the other.
func TestEverySectionIsReadOnce(t *testing.T) {
	t.Parallel()
	bad, err := readFaults(goCode(t), roster.Formation{}, roster.Machine{})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error(b)
	}
}

// A second reader is found by a table's name in a tree, in a Doc and in a struct's tag, and both
// places are named; a second reader of a table handed on is, and so is a row whose reason is gone.
func TestTheReadOnceScanFindsASecondReader(t *testing.T) {
	t.Parallel()
	const (
		at      = "internal/app/observe/zz_plant.go"
		imports = "package observe\nimport \"github.com/birdtable/skein/internal/kernel/tomllines\"\n"
	)
	for name, c := range map[string]struct {
		rel, src, want string // src "" takes rel out
	}{
		"a tree's table": {at, imports + "func f(m map[string]any) any { t, _ := m[\"memory\"].(map[string]any); return t[\"swap_used\"] }\n",
			"memory.swap_used is read by internal/domain/roster and by " + at},
		"a Doc's table": {at, imports + "func f(d spec.Doc) any { t, _ := d.Root.Get(\"memory\"); switch k { case \"swap_used\": return t }; return nil }\n",
			"memory.swap_used is read by internal/domain/roster and by " + at},
		"a Doc's key": {at, imports + "func f(d spec.Doc) any { t, _ := d.Root.Get(\"memory\"); v, _ := t.Table.Get(\"swap_used\"); return v }\n",
			"memory.swap_used is read by internal/domain/roster and by " + at},
		"a struct's tag": {at, imports + "type m struct { Memory struct { Swap string `toml:\"swap_used\"` } `toml:\"memory\"` }\n",
			"memory.swap_used is read by internal/domain/roster and by " + at},
		"a key handed to a helper": {at, imports + "func f(m map[string]any) any { t, _ := m[\"memory\"].(map[string]any); return size(t, \"swap_used\") }\n",
			"memory.swap_used is read by internal/domain/roster and by " + at},
		"a table handed on": {at, imports + "func f(m map[string]any) any { return m[\"budgets\"] }\n",
			"budgets is read by " + at + " and by internal/facts/roster/read/budgets.go"},
		"no reader of a table handed on": {"internal/facts/roster/read/budgets.go", "", "budgets is read by nothing"},
		"a row with no reason":           {"internal/facts/roster/read/lanes.go", "", "lanes is read once now: take its row out of readTwice"},
	} {
		code := goCode(t)
		delete(code, c.rel)
		if c.src != "" {
			code[c.rel] = []byte(c.src)
		}
		bad, err := readFaults(code, roster.Formation{}, roster.Machine{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(bad, []string{c.want}) {
			t.Errorf("%s: found %q, want %q", name, bad, c.want)
		}
	}
}
