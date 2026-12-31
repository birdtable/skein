package repo

import (
	"regexp"
	"strings"
	"testing"
)

// duckdbNoticesFault is what is wrong with tools/notices-duckdb.txt for a go.mod: it must name, on
// its first line, the version of DuckDB's Go bindings go.mod requires, which fixes the DuckDB
// library skein-engine and skein-database link; "" when it does.
func duckdbNoticesFault(notices, mod string) string {
	m := regexp.MustCompile(`(?m)^\s*github\.com/duckdb/duckdb-go-bindings (v\S+)`).FindStringSubmatch(mod)
	if m == nil {
		return "go.mod requires no github.com/duckdb/duckdb-go-bindings, and tools/notices-duckdb.txt is for its library"
	}
	first, _, _ := strings.Cut(notices, "\n")
	if !strings.Contains(first, "github.com/duckdb/duckdb-go-bindings "+m[1]+" ") {
		return "tools/notices-duckdb.txt is not for github.com/duckdb/duckdb-go-bindings " + m[1] +
			", which go.mod requires: read DuckDB's licence files at that version's source again. Its first line: " + first
	}
	return ""
}

// skein-engine and skein-database link DuckDB's ready-built library, and what that library holds of other projects
// no module's files show, so tools/notices-duckdb.txt carries DuckDB's own licence files, and
// THIRD_PARTY_NOTICES ends with it. It is for one version of the library: its first line names
// the bindings version go.mod requires, so a new version is red here until the files are read
// again. The plant: go.mod moved on to another version.
//
// What it costs when this fails: a release's programs link a DuckDB whose bundled projects'
// licences are not the ones its archive carries.
func TestTheDuckDBNoticesAreForTheVersionGoModLinks(t *testing.T) {
	t.Parallel()
	notices, mod := readRepoFile(t, "tools/notices-duckdb.txt"), readRepoFile(t, "go.mod")
	if f := duckdbNoticesFault(notices, mod); f != "" {
		t.Error(f)
	}
	moved := regexp.MustCompile(`(?m)^(\s*github\.com/duckdb/duckdb-go-bindings )v\S+`).ReplaceAllString(mod, "${1}v0.99999.0")
	if moved == mod {
		t.Fatal("the plant took nothing out: go.mod does not require the bindings as this test expects")
	}
	if f := duckdbNoticesFault(notices, moved); !strings.Contains(f, "v0.99999.0") {
		t.Errorf("a go.mod on another version of DuckDB's bindings passed: %q", f)
	}
}
