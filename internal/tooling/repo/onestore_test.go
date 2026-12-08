package repo

// internal/engine/store is the one package that reaches a database: it alone
// imports database/sql, its driver interface and DuckDB, as R8 holds
// os/exec, and no package imports SQLite.

import (
	"slices"
	"strings"
	"testing"
)

// storeOutside is every package in imports that imports database/sql or
// DuckDB and is not internal/engine/store, and every package that imports
// SQLite.
func storeOutside(module string, imports map[string][]string) []string {
	sqlAPI := []string{"database/sql", "database/sql/driver"}
	var out []string
	for pkg, deps := range imports {
		inStore := strings.TrimPrefix(strings.TrimPrefix(pkg, module), "/") == "internal/engine/store"
		for _, d := range deps {
			if slices.Contains(sqlAPI, d) && !inStore ||
				under(d, "github.com/duckdb/duckdb-go/v2") && !inStore ||
				under(d, "modernc.org/sqlite") {
				out = append(out, pkg+" imports "+d)
			}
		}
	}
	slices.Sort(out)
	return out
}

// What it costs when this fails: a reader writes its own SQL outside the
// store's adapter, its one writer and its classified errors, or skein links
// a second database it no longer keeps.
func TestOnlyTheStoreReachesADatabase(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	if module == "" || !slices.Contains(imports[module+"/internal/engine/store"], "database/sql") {
		t.Fatal("go list found no internal/engine/store importing database/sql, so this checked nothing")
	}
	for _, v := range storeOutside(module, imports) {
		t.Errorf("%s, and only internal/engine/store may reach a database", v)
	}
}

// The check above, against planted packages.
func TestTheStoreGuardFindsAPlantedCaller(t *testing.T) {
	t.Parallel()
	const m = "example.com/skein"
	got := storeOutside(m, map[string][]string{
		m + "/internal/kernel/fact":  {"time"},
		m + "/internal/view/read":    {"database/sql"},
		m + "/internal/state":        {"modernc.org/sqlite/lib"},
		m + "/internal/engine/store": {"database/sql", "database/sql/driver", "github.com/duckdb/duckdb-go/v2", "modernc.org/sqlite"},
		m + "/internal/app/usage":    {"github.com/duckdb/duckdb-go/v2"},
	})
	want := []string{
		m + "/internal/app/usage imports github.com/duckdb/duckdb-go/v2",
		m + "/internal/engine/store imports modernc.org/sqlite",
		m + "/internal/state imports modernc.org/sqlite/lib",
		m + "/internal/view/read imports database/sql",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
}
