package repo

import (
	"regexp"
	"strings"
	"testing"
)

// libduckdbTargets is each release target's module of DuckDB's ready-built library, the one
// skein-engine links on that target.
func libduckdbTargets() []string {
	return []string{"darwin-amd64", "darwin-arm64", "linux-amd64", "linux-arm64"}
}

// duckdbNoticesFault is what is wrong with tools/notices-duckdb.txt for a go.mod: it must name, on
// its first line, the version of DuckDB's library go.mod requires for every release target
// (go.duckdb.org/libduckdb/<os>-<arch>), the bytes skein-engine links; "" when it does.
func duckdbNoticesFault(notices, mod string) string {
	first, _, _ := strings.Cut(notices, "\n")
	m := regexp.MustCompile(`go\.duckdb\.org/libduckdb (v\S+) `).FindStringSubmatch(first)
	if m == nil {
		return "tools/notices-duckdb.txt's first line names no go.duckdb.org/libduckdb version: " + first
	}
	var off []string
	for _, target := range libduckdbTargets() {
		v := regexp.MustCompile(`(?m)^\s*go\.duckdb\.org/libduckdb/` + target + ` (v\S+)`).FindStringSubmatch(mod)
		switch {
		case v == nil:
			off = append(off, target+" (not required)")
		case v[1] != m[1]:
			off = append(off, target+" "+v[1])
		}
	}
	if len(off) > 0 {
		return "tools/notices-duckdb.txt is for go.duckdb.org/libduckdb " + m[1] + ", and go.mod requires " + strings.Join(off, ", ") +
			": read DuckDB's licence files at that version's source again"
	}
	return ""
}

// skein-engine links DuckDB's ready-built library, and what that library holds of other projects
// no module's files show, so tools/notices-duckdb.txt carries DuckDB's own licence files, written
// out by hand, and THIRD_PARTY_NOTICES ends with it. It is for one version of the library: its
// first line names the go.duckdb.org/libduckdb version go.mod requires for each release target, so
// a new version is red here until the files are read again. The plants: one target's library moved
// on to another version, and a target's library not required.
//
// What it costs when this fails: a release's skein-engine links a DuckDB whose bundled projects'
// licences are not the ones its archive carries.
func TestTheDuckDBNoticesAreForTheVersionGoModLinks(t *testing.T) {
	t.Parallel()
	notices, mod := readRepoFile(t, "tools/notices-duckdb.txt"), readRepoFile(t, "go.mod")
	if f := duckdbNoticesFault(notices, mod); f != "" {
		t.Error(f)
	}
	arm := regexp.MustCompile(`(?m)^(\s*go\.duckdb\.org/libduckdb/linux-arm64 )v\S+`)
	moved := arm.ReplaceAllString(mod, "${1}v0.99999.0")
	if moved == mod {
		t.Fatal("the plant took nothing out: go.mod does not require the library as this test expects")
	}
	if f := duckdbNoticesFault(notices, moved); !strings.Contains(f, "linux-arm64 v0.99999.0") {
		t.Errorf("a go.mod on another version of DuckDB's library for linux-arm64 passed: %q", f)
	}
	if f := duckdbNoticesFault(notices, arm.ReplaceAllString(mod, "")); !strings.Contains(f, "linux-arm64 (not required)") {
		t.Errorf("a go.mod without DuckDB's library for linux-arm64 passed: %q", f)
	}
}
