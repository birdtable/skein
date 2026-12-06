package repo

// The index is the one package that reaches SQLite.
// database/sql and the driver are imported only by internal/index, as R8
// holds os/exec, and the index and a runtime never import each other: the
// facts and the file a feeder names live in internal/kernel/fact, the leaf
// both import (a runtime is L1, the index L2, the leaf L0).

import (
	"slices"
	"strings"
	"testing"
)

// store are the imports only internal/index may make.
var store = []string{"database/sql", "database/sql/driver", "modernc.org/sqlite"}

// storeOutside is every package in imports that imports one of store and
// is not internal/index, every package under internal/index that imports
// the transcript parser, and every runtime package that imports the index.
func storeOutside(module string, imports map[string][]string) []string {
	var out []string
	for pkg, deps := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		inIndex := rel == "internal/index" || strings.HasPrefix(rel, "internal/index/")
		inRuntime := rel == "internal/runtime" || strings.HasPrefix(rel, "internal/runtime/") || strings.HasPrefix(rel, "internal/adapters/runtime/")
		for _, d := range deps {
			if !inIndex && (slices.Contains(store, d) || strings.HasPrefix(d, "modernc.org/sqlite/")) {
				out = append(out, pkg+" imports "+d)
			}
			if inIndex && d == module+"/internal/adapters/runtime/claude/transcript" || inRuntime && d == module+"/internal/index" {
				out = append(out, pkg+" imports "+d)
			}
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a reader writes its own SQL against the
// index, outside the access layer's deadlines, lock and classified errors,
// or the parser and the index import each other.
func TestOnlyTheIndexReachesSQLite(t *testing.T) {
	module, imports := goImports(t)
	if module == "" || !slices.Contains(imports[module+"/internal/index"], "database/sql") {
		t.Fatal("go list found no internal/index importing database/sql, so this checked nothing")
	}
	for _, v := range storeOutside(module, imports) {
		t.Errorf("%s, and only internal/index may reach SQLite, and the parser reach only its leaf", v)
	}
}

// The check above, against planted packages.
func TestTheStoreGuardFindsAPlantedCaller(t *testing.T) {
	const m = "example.com/skein"
	got := storeOutside(m, map[string][]string{
		m + "/internal/index":                              {"database/sql", "modernc.org/sqlite"},
		m + "/internal/kernel/fact":                        {"time"},
		m + "/internal/view/read":                          {"database/sql"},
		m + "/internal/state":                              {"modernc.org/sqlite/lib"},
		m + "/internal/index/feed":                         {m + "/internal/adapters/runtime/claude/transcript"},
		m + "/internal/adapters/runtime/claude/transcript": {m + "/internal/kernel/fact"},
		m + "/internal/adapters/runtime/claude":            {m + "/internal/index"},
	})
	want := []string{
		m + "/internal/adapters/runtime/claude imports " + m + "/internal/index",
		m + "/internal/index/feed imports " + m + "/internal/adapters/runtime/claude/transcript",
		m + "/internal/state imports modernc.org/sqlite/lib",
		m + "/internal/view/read imports database/sql",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
}
