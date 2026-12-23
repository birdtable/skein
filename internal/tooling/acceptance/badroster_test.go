package acceptance

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
	acmeset "github.com/birdtable/skein/internal/tooling/fixtures"
)

// Thirteen bad roster and machine files through skein fleet check, each made from
// the acme set by one change, and what a person reads back held as one
// golden table, testdata/badroster/errors.golden: the exit code, stdout
// less the banner and stderr, the case's temp folder written as $ROOT.
// A bad key or value is told one way in every file (domain/roster's
// errors.go); this pins the words, so a change is seen as a diff of the
// table. A misspelt key outside the security class is a
// warning, and check passes it: the first four cases and the
// unknown table show it.
//
// What it costs when this fails: an error a person reads changes words,
// stream or exit code with no golden line moving.
func TestBadRosterErrors(t *testing.T) {
	t.Parallel()
	pad := "# " + strings.Repeat("x", 1<<20) + "\n"
	cases := []struct {
		name string
		file string // below the acme project; "" for a --file that is not there
		edit func(string) string
	}{
		{"misspelt key in skein.toml", "skein.toml", appendLine(`capp = 3`, `cap      = 12`)},
		{"misspelt key in a kind", "kinds/builder.toml", appendLine(`modell = "opus"`, "")},
		{"misspelt key in an agent", "agents/web-builder.toml", appendLine(`contxt = 100_000`, "")},
		{"misspelt key in machine.toml", "xdg/skein/machine.toml", appendLine(`capp = 2`, `cap = 8`)},
		{"wrong type for an integer", "skein.toml", replace(`cap      = 12`, `cap      = "twelve"`)},
		{"wrong type for a list", "kinds/builder.toml", replace(`allow           = ["Bash(npm test*)", "Bash(git push *)"]`, `allow           = "Bash(npm test*)"`)},
		{"wrong type for a duration", "kinds/builder.toml", replace(`idle_timeout    = "30m"`, `idle_timeout    = "soon"`)},
		{"an unknown table", "skein.toml", func(s string) string { return s + "\n[widgets]\ncount = 1\n" }},
		{"a repeated agent", "skein.toml", func(s string) string {
			return s + `hub         = { kind = "orchestrator", team = "core", repo = "acme/hq" }` + "\n"
		}},
		{"a bad name", "skein.toml", func(s string) string {
			return s + `"Builder 3!" = { kind = "builder", team = "shop", reports_to = "shop-lead", repo = "acme/shop" }` + "\n"
		}},
		{"a missing file", "", nil},
		{"a file over the size cap", "skein.toml", func(s string) string { return pad + s }},
		{"a value out of range in machine.toml", "xdg/skein/machine.toml", func(s string) string { return s + "\n[store]\nkeep_days = -1\n" }},
	}
	var table strings.Builder
	for i, c := range cases {
		root := copyAcme(t)
		roster := filepath.Join(root, "skein.toml")
		if c.file == "" {
			roster = filepath.Join(root, "nowhere", "skein.toml")
		} else {
			p := filepath.Join(root, filepath.FromSlash(c.file))
			b, err := os.ReadFile(p) //nolint:gosec // a copy of the fixtures in the case's temp folder
			if err != nil {
				t.Fatal(err)
			}
			after := c.edit(string(b))
			if after == string(b) {
				t.Fatalf("case %d (%s) changed nothing in %s: the fixture moved", i+1, c.name, c.file)
			}
			if err := os.WriteFile(p, []byte(after), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		env := map[string]string{"XDG_CONFIG_HOME": filepath.Join(root, "xdg"), "XDG_STATE_HOME": t.TempDir()}
		r := clitest.Run(t, env, "fleet", "check", "--file", roster)
		clean := func(s string) string { return strings.ReplaceAll(banner.ReplaceAllString(s, ""), root, "$ROOT") }
		fmt.Fprintf(&table, "=== %d. %s (%s)\nexit %d\n--- stdout\n%s--- stderr\n%s", i+1, c.name, orNone(c.file), r.Code, clean(r.Stdout), clean(r.Stderr))
	}
	holdGolden(t, filepath.Join("testdata", "badroster", "errors.golden"), table.String())
}

// appendLine adds line after the line after, or at the end of the file's
// top table when after is "".
func appendLine(line, after string) func(string) string {
	return func(s string) string {
		if after == "" {
			return line + "\n" + s
		}
		return strings.Replace(s, after+"\n", after+"\n"+line+"\n", 1)
	}
}

// replace swaps the one line from for to.
func replace(from, to string) func(string) string {
	return func(s string) string { return strings.Replace(s, from, to, 1) }
}

// orNone is a case's file, or what stands for none.
func orNone(file string) string {
	if file == "" {
		return "no file"
	}
	return file
}

// copyAcme is a copy of the acme project, its xdg folder with it, in a temp
// folder of the case's own.
func copyAcme(t *testing.T) string {
	t.Helper()
	src, dst := acmeset.Project("acme"), t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o750)
		}
		b, err := os.ReadFile(p) //nolint:gosec // a tracked fixture
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// holdGolden holds got to the file at p, which SKEIN_GOLDEN=write writes
// again for review.
func holdGolden(t *testing.T, p, got string) {
	t.Helper()
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p) //nolint:gosec // the test's own golden file
	if err != nil {
		t.Fatalf("%v: SKEIN_GOLDEN=write go test -run %s writes it", err, t.Name())
	}
	if string(want) != got {
		t.Errorf("%s is not what the binary prints now, first at line %d (SKEIN_GOLDEN=write writes it again):\n--- got\n%s", p, firstDiff(string(want), got), got)
	}
}
