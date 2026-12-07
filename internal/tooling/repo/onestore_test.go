package repo

// The index is the one package that reaches SQLite, and internal/engine/store
// the one that reaches DuckDB. database/sql and its driver interface are
// imported by those two alone, as R8 holds os/exec, and the index and a
// runtime never import each other: the facts and the file a feeder names
// live in internal/kernel/fact, the leaf both import (a runtime is L1, the
// index L2, the leaf L0).

import (
	"slices"
	"strings"
	"testing"
)

// storeOutside is every package in imports that imports database/sql and is
// neither internal/index nor internal/engine/store, that imports SQLite and
// is not internal/index, or that imports DuckDB and is not
// internal/engine/store; every package under internal/index that imports
// the transcript parser; and every runtime package that imports the index.
func storeOutside(module string, imports map[string][]string) []string {
	sqlAPI := []string{"database/sql", "database/sql/driver"}
	var out []string
	for pkg, deps := range imports {
		rel := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/")
		inIndex := under(rel, "internal/index")
		inDuck := rel == "internal/engine/store"
		inRuntime := under(rel, "internal/runtime") || strings.HasPrefix(rel, "internal/adapters/runtime/")
		for _, d := range deps {
			if slices.Contains(sqlAPI, d) && !inIndex && !inDuck ||
				under(d, "modernc.org/sqlite") && !inIndex ||
				under(d, "github.com/duckdb/duckdb-go/v2") && !inDuck {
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
// or against the store outside its adapter, or the parser and the index
// import each other.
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
		m + "/internal/engine/store":                       {"database/sql", "database/sql/driver", "github.com/duckdb/duckdb-go/v2", "modernc.org/sqlite"},
		m + "/internal/index/read":                         {"github.com/duckdb/duckdb-go/v2"},
	})
	want := []string{
		m + "/internal/adapters/runtime/claude imports " + m + "/internal/index",
		m + "/internal/engine/store imports modernc.org/sqlite",
		m + "/internal/index/feed imports " + m + "/internal/adapters/runtime/claude/transcript",
		m + "/internal/index/read imports github.com/duckdb/duckdb-go/v2",
		m + "/internal/state imports modernc.org/sqlite/lib",
		m + "/internal/view/read imports database/sql",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
}
