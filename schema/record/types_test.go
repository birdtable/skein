package record

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Every file of the schema module imports the standard library only, the
// module's own packages (schema/ddl reads schema/record, schema/gen reads
// schema itself), or go-sql, which renders the DDL: a reader who takes the
// schema takes nothing else with it.
//
// What it costs when this fails: the one public schema pulls skein's
// packages, or a library's, into every program that reads it.
func TestNoImports(t *testing.T) {
	const module = "github.com/birdtable/skein/schema"
	// go-sql renders the record's DDL (schema/ddl), and is the one module
	// outside the standard library the schema may import.
	const goSQL = "github.com/birdtable/go-sql"
	read := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		read++
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value) //nolint:errcheck // the parser read it as a string
			if first, _, _ := strings.Cut(p, "/"); strings.Contains(first, ".") && p != module && !strings.HasPrefix(p, module+"/") &&
				p != goSQL && !strings.HasPrefix(p, goSQL+"/") {
				t.Errorf("%s imports %s, outside the standard library and go-sql", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read == 0 {
		t.Error("no file of the schema module was read")
	}
}

// A table that checks is registered and listed by name; one that does not,
// or a name taken twice, stops the program at init, saying what is wrong.
func TestATableIsCheckedAsItIsRegistered(t *testing.T) {
	ok := Table{Name: "zz_runs", Kind: Fact, PrimaryKey: []string{"id"},
		Columns: []Column{{Name: "id", Type: Text}, {Name: "at", Type: Integer}},
		Indexes: []Index{{Name: "zz_runs_at", Columns: []string{"at"}}}}
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	Register(ok)
	t.Cleanup(func() { mu.Lock(); delete(tables, ok.Name); mu.Unlock() })
	if got := Tables(); len(got) == 0 || got[len(got)-1].Name != "zz_runs" {
		t.Errorf("Tables() = %v", got)
	}
	for _, c := range []struct {
		t    Table
		want string
	}{
		{Table{Name: "x", Kind: "view", Columns: ok.Columns}, `kind "view"`},
		{Table{Name: "x", Kind: Fact, Class: "weekly", Columns: ok.Columns}, `class "weekly"`},
		{Table{Name: "x", Kind: Fact}, "no columns"},
		{Table{Name: "x", Kind: Fact, Columns: []Column{{Name: "a", Type: Text}, {Name: "a", Type: Text}}}, "named twice"},
		{Table{Name: "x", Kind: Fact, Columns: []Column{{Name: "a", Type: "uuid"}}}, `type "uuid"`},
		{Table{Name: "x", Kind: Fact, Columns: []Column{{Name: "a", Type: Bool, Check: "a IN (0, 1)"}}}, "a bool with a CHECK"},
		{Table{Name: "x", Kind: Fact, Columns: ok.Columns, PrimaryKey: []string{"nope"}}, "key names nope"},
		{Table{Name: "x", Kind: Fact, Columns: ok.Columns, Indexes: []Index{{Name: "i", Columns: []string{"nope"}}}}, "index i names nope"},
		{Table{Name: "x", Kind: Live, PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Type: Text}, {Name: "a", Type: Text, Writer: "observe"}, {Name: "b", Type: Text}}}, `column b names writer ""`},
		{Table{Name: "x", Kind: Live, PrimaryKey: []string{"id"}, Columns: []Column{{Name: "id", Type: Text, Writer: "observe"}, {Name: "a", Type: Text, Writer: "observe"}}}, `column id names writer "observe"`},
		{ok, "registered twice"},
	} {
		func() {
			defer func() {
				if r, _ := recover().(string); !strings.Contains(r, c.want) {
					t.Errorf("Register(%s): %q, want a panic saying %q", c.t.Name, r, c.want)
				}
			}()
			Register(c.t)
		}()
	}
}
