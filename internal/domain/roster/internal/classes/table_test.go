package classes

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// configDir is the package that holds the key table today,
// internal/config's keys in keys.go.
var configDir = filepath.Join("..", "..", "..", "..", "config")

// A row is one key of the table: its name, its class, its TOML type and the
// levels that may set it, in the words the golden prints, and for a key
// the roster proposes, its mark and its default.
type row struct{ name, class, typ, levels, mark string }

func (r row) String() string {
	s := fmt.Sprintf("%-22s %-10s %-6s %s", r.name, r.class, r.typ, r.levels)
	if r.mark != "" {
		s += "  " + r.mark
	}
	return s
}

// proposedRows are the keys the roster proposes beyond config's table,
// after its keys, each marked proposed with its default.
func proposedRows() []row {
	var out []row
	for _, k := range roster.ProposedKeys() {
		r := row{name: k.Name, class: k.Class, typ: k.Type, levels: k.Levels}
		if k.Proposed {
			r.mark = "proposed, default " + k.Default
		}
		out = append(out, r)
	}
	return out
}

// TestKeyTable holds every key of internal/config's table, in its order, to
// testdata/key-table.golden. The table is read from its source, since
// nothing exports it and this ticket adds no code: each composite literal
// of the keys var, its name constant resolved across the package, a missing
// class read as Scalar, the zero Class, and each class printed as the
// word Legacy reads it as. After them come the keys
// the roster proposes, each marked proposed with its default.
// SKEIN_GOLDEN=write writes it again.
//
// What it costs when this fails: a key changes its class, type or levels
// with no golden line moving, and a rename meant to change names only
// changes how a key merges.
func TestKeyTable(t *testing.T) {
	t.Parallel()
	rows := append(readTable(t), proposedRows()...)
	var got strings.Builder
	fmt.Fprintf(&got, "# key                  class      type   levels\n")
	for _, r := range rows {
		fmt.Fprintln(&got, r)
	}
	p := filepath.Join("testdata", "key-table.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(p, []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v: SKEIN_GOLDEN=write go test -run TestKeyTable writes it", err)
	}
	want := map[string]string{}
	var order []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(l); len(f) > 0 && !strings.HasPrefix(l, "#") {
			want[f[0]] = l
			order = append(order, f[0])
		}
	}
	seen := map[string]bool{}
	var now []string
	for _, r := range rows {
		seen[r.name] = true
		now = append(now, r.name)
		switch w, ok := want[r.name]; {
		case !ok:
			t.Errorf("%s is a key the golden does not hold: %s", r.name, r)
		case w != r.String():
			t.Errorf("%s moved:\n  golden %s\n  table  %s", r.name, w, r)
		}
	}
	for _, n := range order {
		if !seen[n] {
			t.Errorf("%s is in the golden and no longer a key", n)
		}
	}
	if !t.Failed() && strings.Join(order, " ") != strings.Join(now, " ") {
		t.Errorf("the keys are in another order than the golden's, which is config show's:\n  golden %s\n  table  %s", strings.Join(order, " "), strings.Join(now, " "))
	}
}

// The roster has six key classes, each named by its word and read
// back from it, with Locked new and no key of config's table in it; config's
// five names read as the classes they now are, Scalar as override and
// Ceiling as strictest, each keeping the value config gives it (11.2).
//
// What it costs when this fails: a class prints under one word and parses
// under another, and a key read through Legacy merges by another class
// than config's.
func TestTheSixClasses(t *testing.T) {
	t.Parallel()
	want := []string{"override", "strictest", "grant", "deny", "accumulate", "locked"}
	if len(All()) != len(want) {
		t.Fatalf("%d classes, want %d", len(All()), len(want))
	}
	for i, c := range All() {
		if c.String() != want[i] {
			t.Errorf("class %d is %q, want %q", i, c, want[i])
		}
		if p, ok := Parse(want[i]); !ok || p != c {
			t.Errorf("Parse(%q) = %v %v, want %v", want[i], p, ok, c)
		}
	}
	for name, c := range map[string]Class{"Scalar": Override, "Ceiling": Strictest, "Grant": Grant, "Deny": Deny, "Accumulate": Accumulate} {
		if got, ok := Legacy(name); !ok || got != c {
			t.Errorf("Legacy(%q) = %v %v, want %v", name, got, ok, c)
		}
	}
	// config's iota: Scalar 0, Ceiling 1, Grant 2, Deny 3, Accumulate 4
	if Override != 0 || Strictest != 1 || Grant != 2 || Deny != 3 || Accumulate != 4 {
		t.Error("a class left config's value")
	}
	for _, bad := range []string{"Locked", "scalar", ""} {
		if _, ok := Legacy(bad); ok {
			t.Errorf("Legacy read %q, which config does not declare", bad)
		}
	}
	if _, ok := Parse("ceiling"); ok {
		t.Error("Parse read an old name")
	}
	if s := Class(9).String(); s != "class(9)" {
		t.Errorf("an unknown class prints %q", s)
	}
	for _, r := range readTable(t) {
		if r.class == Locked.String() {
			t.Errorf("%s is locked, and no key is", r.name)
		}
	}
}

// readTable is the keys var of internal/config, read from its source.
func readTable(t *testing.T) []row {
	t.Helper()
	fset := token.NewFileSet()
	src := readDecls(t, fset)
	if src.table == nil {
		t.Fatalf("no keys var in %s: the table moved, and this test reads it from its source", configDir)
	}
	var rows []row
	for _, el := range src.table.Elts {
		r, bad := rowOf(el, src)
		if bad != "" {
			t.Fatalf("%s: %s", fset.Position(el.Pos()), bad)
		}
		rows = append(rows, r)
	}
	if names := sortedNames(rows); len(names) != len(rows) {
		t.Fatalf("a key is in the table twice: %v", names)
	}
	return rows
}

// decls is what the table's rows name, read from the package: each string
// constant's value, each []Level var's levels, and the keys literal.
type decls struct {
	strs   map[string]string
	levels map[string][]string
	table  *ast.CompositeLit
}

// readDecls reads the package's non-test files for what a row names.
func readDecls(t *testing.T, fset *token.FileSet) decls {
	t.Helper()
	ents, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatal(err)
	}
	d := decls{strs: map[string]string{}, levels: map[string][]string{}}
	for _, e := range ents {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(configDir, n), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(x ast.Node) bool {
			if v, ok := x.(*ast.ValueSpec); ok {
				d.note(v)
			}
			return true
		})
	}
	return d
}

// note keeps what one declaration gives a row.
func (d *decls) note(v *ast.ValueSpec) {
	for i, id := range v.Names {
		if i >= len(v.Values) {
			return
		}
		switch x := v.Values[i].(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				d.strs[id.Name] = s
			}
		case *ast.CompositeLit:
			if id.Name == "keys" {
				d.table = x
				continue
			}
			if a, ok := x.Type.(*ast.ArrayType); ok && ident(a.Elt) == "Level" {
				for _, el := range x.Elts {
					d.levels[id.Name] = append(d.levels[id.Name], strings.ToLower(ident(el)))
				}
			}
		}
	}
}

// rowOf is one key literal as a row, or what is wrong with it.
func rowOf(el ast.Expr, d decls) (row, string) {
	lit, ok := el.(*ast.CompositeLit)
	if !ok {
		return row{}, "a key that is not a literal"
	}
	r := row{class: "Scalar"}
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return row{}, "a key's field without its name"
		}
		switch ident(kv.Key) {
		case "name":
			r.name = nameOf(kv.Value, d.strs)
		case "class":
			r.class = ident(kv.Value)
		case "typ":
			r.typ = strings.ToLower(strings.TrimPrefix(ident(kv.Value), "t"))
		case "levels":
			ls, ok := d.levels[ident(kv.Value)]
			if !ok {
				return row{}, "levels " + ident(kv.Value) + " is no []Level var"
			}
			r.levels = strings.Join(ls, " ")
		}
	}
	if r.name == "" || r.typ == "" || r.levels == "" {
		return row{}, fmt.Sprintf("a key without its name, type or levels: %+v", r)
	}
	c, ok := Legacy(r.class)
	if !ok {
		return row{}, "class " + r.class + " is none Legacy reads: name it in classes.go"
	}
	r.class = c.String()
	return r, ""
}

// nameOf is a key's name: a string literal, or a constant the package holds.
func nameOf(e ast.Expr, strs map[string]string) string {
	if b, ok := e.(*ast.BasicLit); ok {
		s, _ := strconv.Unquote(b.Value)
		return s
	}
	return strs[ident(e)]
}

// ident is an identifier's name, "" for anything else.
func ident(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// sortedNames is the distinct key names, sorted.
func sortedNames(rows []row) []string {
	set := map[string]bool{}
	for _, r := range rows {
		set[r.name] = true
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
