package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #3840 (LC-4): the proof's go tier is one call, gate go, which runs go test -json and judges
// each red by gate/flakes.yaml. Planted in a module of the test's own, with the clone's module
// path so the rows read as the real file's: a listed flake that fails once and then passes ends
// the tier green with one "retried: ... ok" line; a red no row matches, a listed flake red again
// on its retry, one that panics and a package that does not build each keep it red. The exit code is the tier's,
// read from the process.
//
// What it costs when this fails: the proof holds for a ruling on a known flake again, or a real
// red is retried until it passes and lands.
func TestTheGoTierRetriesAKnownFlakeOnceAndKeepsAnyOtherRedRed(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "gate")
	if out, code := isolate.Exec(t, root(t), nil, "", "go", "build", "-o", gate, "./internal/tooling/gate"); code != 0 {
		t.Fatalf("go build the gate: exit %d\n%s", code, out)
	}
	retried := regexp.MustCompile(`(?m)^retried: `)
	for _, c := range []struct {
		name string
		pkgs []string
		code int
		says []string
		ok   int
	}{
		{"a flake that fails once, beside a green", []string{"flaky", "steady"}, 0,
			[]string{"retried: gate/flakes.yaml:3 plant/flaky TestFlaky (#818) ok"}, 1},
		{"control: a red no row matches", []string{"flaky", "steady", "broken"}, 1,
			[]string{"red: plant/broken TestBroken matches no row of gate/flakes.yaml", "retried: gate/flakes.yaml:3 plant/flaky TestFlaky (#818) ok"}, 1},
		{"control: a listed flake red again on its retry", []string{"always"}, 1,
			[]string{"retried: gate/flakes.yaml:4 plant/always TestAlways (#818) red"}, 1},
		{"control: a listed flake that panics", []string{"panics", "steady"}, 1,
			[]string{"red: plant/panics TestPanics panicked"}, 0},
		{"control: a package that does not build", []string{"steady", "nobuild"}, 1,
			[]string{"red: plant/nobuild failed with no test failing"}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := plantModule(t, c.pkgs)
			env := append(testkit.Clean(os.Environ()), "GOWORK=off", "GOFLAGS=")
			args := []string{"go", "-count=1"}
			for _, p := range c.pkgs {
				args = append(args, "./plant/"+p)
			}
			out, code := isolate.Exec(t, dir, env, "", gate, args...)
			if code != c.code {
				t.Errorf("exit %d, want %d:\n%s", code, c.code, out)
			}
			for _, s := range c.says {
				if !strings.Contains(out, s) {
					t.Errorf("it did not say %q:\n%s", s, out)
				}
			}
			if n := len(retried.FindAllString(out, -1)); n != c.ok {
				t.Errorf("%d retried lines, want %d:\n%s", n, c.ok, out)
			}
		})
	}
}

// plantModule writes a module named as the clone's, with gate/flakes.yaml and the packages
// asked for under plant/: flaky fails once with its row's text and then passes, steady passes,
// broken fails with text no row matches, always fails every time with a listed text, panics
// panics with one, and nobuild does not compile.
func plantModule(t *testing.T, pkgs []string) string {
	t.Helper()
	dir := t.TempDir()
	mark := filepath.Join(dir, "flaky.ran")
	src := map[string]string{
		"flaky":   fmt.Sprintf("if _, err := os.Stat(%q); err != nil {\n\t\t_ = os.WriteFile(%[1]q, nil, 0o600)\n\t\tt.Fatal(\"SQLITE_BUSY\")\n\t}", mark),
		"steady":  "_ = os.Getpid()",
		"broken":  "_ = os.Getpid()\n\tt.Fatal(\"got 3 rows, want 2\")",
		"always":  "_ = os.Getpid()\n\tt.Fatal(\"SQLITE_BUSY\")",
		"nobuild": "_ = os.Getpid()\n\tnot go",
		"panics":  "_ = os.Getpid()\n\tpanic(\"SQLITE_BUSY\")",
	}
	goVersion := strings.TrimPrefix(regexp.MustCompile(`(?m)^go \S+`).FindString(read(t, "go.mod")), "go ")
	write(t, dir, "go.mod", "module "+strings.TrimSuffix(module, "/")+"\n\ngo "+goVersion+"\n")
	write(t, dir, "gate/flakes.yaml", "format: 1\nflakes:\n"+
		"  - {test: TestFlaky, package: plant/flaky, text: \"SQLITE_BUSY\", ticket: \"#818\", added: 2026-12-04}\n"+
		"  - {test: TestAlways, package: plant/always, text: \"SQLITE_BUSY\", ticket: \"#818\", added: 2026-12-04}\n"+
		"  - {test: TestPanics, package: plant/panics, text: \"SQLITE_BUSY\", ticket: \"#818\", added: 2026-12-04}\n")
	for _, p := range pkgs {
		name := strings.ToUpper(p[:1]) + p[1:]
		write(t, dir, filepath.Join("plant", p, p+"_test.go"), fmt.Sprintf(
			"package %s\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc Test%s(t *testing.T) {\n\t%s\n}\n", p, name, src[p]))
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	return dir
}
