package repo

// #1573: the differential test's PostgreSQL 18 (embedded-postgres) and its
// driver (pgx) are required by internal/tooling/differential/differential.mod,
// a modfile beside the package, and never by the root go.mod: skein is one
// module (A-22), so the binary and a go install of skein gain neither. Every
// file of the package but doc.go, which imports nothing, is built under
// the differential tag, and the root go.mod ignores its folder, so neither
// the root's ./... nor its tidy reads an import its go.mod does not hold
// (tidy_test.go).

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// differentialDir is the test-only package that takes PostgreSQL.
const differentialDir = "internal/tooling/differential/"

// postgresModules are the modules only differential.mod may require.
func postgresModules() []string {
	return []string{"github.com/fergusstrange/embedded-postgres", "github.com/jackc/pgx/"}
}

// importDecl is an import declaration at the start of a line.
var importDecl = regexp.MustCompile(`(?m)^import\b`)

// rootModFaults is each line of the root go.mod or go.sum that names a
// PostgreSQL module, each Go file of the differential package not under
// its build tag but doc.go, which imports nothing, and a differential.mod that requires neither module, so
// the test is seen to read the modfile that holds them.
func rootModFaults(files map[string][]byte) []string {
	var out []string
	for _, f := range []string{"go.mod", "go.sum"} {
		for line := range strings.Lines(string(files[f])) {
			for _, m := range postgresModules() {
				if strings.Contains(line, m) {
					out = append(out, fmt.Sprintf("%s names %s: %q; it is differential.mod's alone", f, m, strings.TrimSpace(line)))
				}
			}
		}
	}
	mod := string(files[differentialDir+"differential.mod"])
	for _, m := range postgresModules() {
		if !strings.Contains(mod, "\t"+m) {
			out = append(out, fmt.Sprintf("%sdifferential.mod does not require %s", differentialDir, m))
		}
	}
	if importDecl.Match(files[differentialDir+"doc.go"]) {
		out = append(out, differentialDir+"doc.go imports: it is the package's one untagged file, its name alone")
	}
	for p, src := range files {
		if path.Dir(p)+"/" == differentialDir && strings.HasSuffix(p, ".go") && p != differentialDir+"doc.go" && !strings.HasPrefix(string(src), "//go:build differential\n") {
			out = append(out, fmt.Sprintf("%s does not begin //go:build differential: the root's ./... would compile it without pgx", p))
		}
	}
	slices.Sort(out)
	return out
}

// The root go.mod and go.sum hold no embedded-postgres or pgx line,
// differential.mod requires both, and every Go file of the differential
// package is under its tag. A pgx line planted in go.mod, one in go.sum and
// a file without the tag are each found.
//
// What it costs when this fails: the binary, or a go install of skein,
// fetches a database and its driver that only one test uses.
func TestRootModuleHasNoPostgres(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for p, f := range repoTree(t) {
		files[p] = f.Data
	}
	for _, f := range rootModFaults(files) {
		t.Error(f)
	}
	for name, plant := range map[string]map[string][]byte{
		"pgx in go.mod":       {"go.mod": append(slices.Clone(files["go.mod"]), "\nrequire github.com/jackc/pgx/v5 v5.13.0\n"...)},
		"pgx in go.sum":       {"go.sum": append(slices.Clone(files["go.sum"]), "github.com/jackc/pgx/v5 v5.13.0 h1:x=\n"...)},
		"an untagged file":    {differentialDir + "plain.go": []byte("package differential\n")},
		"an import in doc.go": {differentialDir + "doc.go": []byte("package differential\n\nimport _ \"github.com/jackc/pgx/v5\"\n")},
	} {
		planted := maps.Clone(files)
		maps.Copy(planted, plant)
		if len(rootModFaults(planted)) == 0 {
			t.Errorf("%s was not found", name)
		}
	}
}
