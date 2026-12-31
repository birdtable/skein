package repo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// duckdbMark is what names a DuckDB package in an import path: a package
// of the module's own (internal/adapters/store/duckdb) or the driver's
// module (github.com/marcboeker/go-duckdb), which needs cgo.
const duckdbMark = "duckdb"

// engineStore is the module's own DuckDB package, named by its path: read
// with cgo off it has no file and so no import, and the driver it links
// with cgo on is not in the closure to find.
const engineStore = "internal/database/store"

// engineUpkeep is the package that opens the store's files for their
// upkeep, which cgo off reads as empty too.
const engineUpkeep = "internal/database/upkeep"

// isDuckDB is whether the import d, of module, is a DuckDB package.
func isDuckDB(module, d string) bool {
	return strings.Contains(strings.ToLower(d), duckdbMark) || d == module+"/"+engineStore || d == module+"/"+engineUpkeep
}

// duckdbFaults are the imports of closure that name a DuckDB package,
// each with the chain of imports that links it from root. closure is
// plainClosure's; imports are read for every package in it, so a driver
// outside the module is found as the import of the package that names it.
func duckdbFaults(module, root string, closure map[string]string, imports map[string][]string) []string {
	rel := func(p string) string { return strings.TrimPrefix(p, module+"/") }
	var out []string
	for p := range closure {
		for _, d := range imports[p] {
			if !isDuckDB(module, d) {
				continue
			}
			chain := []string{rel(d), rel(p)}
			for at := closure[p]; at != ""; at = closure[at] {
				chain = append(chain, rel(at))
			}
			slices.Reverse(chain)
			out = append(out, rel(d)+" is linked into "+rel(root)+", by "+strings.Join(chain, " -> ")+": the binary is built with CGO_ENABLED=0 and starts a hook in milliseconds, and DuckDB brings C code and size")
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// cmd/skein and cmd/skein-hook are built without cgo and a hook starts in a
// few milliseconds, so no package a program of the client links may be a
// DuckDB one, whether the module's own or the driver's. Nor may the Engine's,
// cmd/skein-engine: the databases' own program, cmd/skein-database, alone opens
// a DuckDB file, and the Engine asks it. The release's CGO_ENABLED=0 build of the client would
// fail on a cgo-only package too, but later and without the chain.
//
// What it costs when this fails: the hook's start time and the binary's
// size move, the release build breaks, or a second process opens a
// database another holds, and the import that did it is
// found by reading a build error.
func TestTheClientLinksNoDuckDB(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	for _, own := range []string{engineStore, engineUpkeep} {
		if _, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(own), "doc.go")); err != nil {
			t.Fatalf("no package at %s, so a link to it is not seen: %v", own, err)
		}
	}
	for _, program := range append(clientCommands(), "cmd/skein-engine") {
		from := module + "/" + program
		if _, ok := imports[from]; !ok {
			t.Errorf("go list found no %s, so there is no build to hold", from)
		}
		for _, f := range duckdbFaults(module, from, plainClosure(module, from, imports), imports) {
			t.Error(f)
		}
	}
}

// The check against a planted package: a DuckDB package of the module and
// the driver, two imports deep, are named with their chain, and with the
// import gone nothing is found; the module's engine store is found by its
// path, with no import of its own, as cgo off reads it.
func TestDuckDBFaultsNameTheChain(t *testing.T) {
	t.Parallel()
	m := "example.com/acme"
	imports := map[string][]string{
		m + "/cmd/skein":                      {m + "/internal/cli/cmd", "os"},
		m + "/internal/cli/cmd":               {m + "/internal/adapters/store/duckdb", m + "/internal/kernel/spec"},
		m + "/internal/adapters/store/duckdb": {"github.com/marcboeker/go-duckdb"},
	}
	root := m + "/cmd/skein"
	got := duckdbFaults(m, root, plainClosure(m, root, imports), imports)
	want := []string{
		"github.com/marcboeker/go-duckdb is linked into cmd/skein, by cmd/skein -> internal/cli/cmd -> internal/adapters/store/duckdb -> github.com/marcboeker/go-duckdb: ",
		"internal/adapters/store/duckdb is linked into cmd/skein, by cmd/skein -> internal/cli/cmd -> internal/adapters/store/duckdb: ",
	}
	if len(got) != 2 {
		t.Fatalf("faults %q", got)
	}
	for i, w := range want {
		if !strings.HasPrefix(got[i], w) {
			t.Errorf("fault %d is %q, want it to start %q", i, got[i], w)
		}
	}
	delete(imports, m+"/internal/adapters/store/duckdb")
	imports[m+"/internal/cli/cmd"] = []string{m + "/internal/kernel/spec"}
	if got := duckdbFaults(m, root, plainClosure(m, root, imports), imports); len(got) != 0 {
		t.Errorf("faults %q with no DuckDB import", got)
	}
	// the module's store and its upkeep, read with cgo off: no file, no import, and still found
	for _, own := range []string{engineStore, engineUpkeep} {
		imports[m+"/internal/cli/cmd"] = []string{m + "/" + own}
		imports[m+"/"+own] = nil
		if got := duckdbFaults(m, root, plainClosure(m, root, imports), imports); len(got) != 1 || !strings.HasPrefix(got[0], own+" is linked into cmd/skein, by cmd/skein -> internal/cli/cmd -> "+own+": ") {
			t.Errorf("%s with no import: faults %q", own, got)
		}
	}
}
