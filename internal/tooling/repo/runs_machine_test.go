//go:build machine

package repo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// The control for R8's judge (runs_test.go): it makes a git repo of its own,
// so it reads the machine and sits under //go:build machine:
// `go test -tags machine -run Hatch ./internal/tooling/repo`.

// hatchRuns is `hatch runs --rules rules --root root`, at the repo's pinned
// hatch: its exit code and what it printed.
func hatchRuns(t *testing.T, rules, root string) (int, string) {
	t.Helper()
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command("go", "tool", "-modfile="+filepath.Join(repo, "tools", "hatch.mod"), "hatch", "runs", "--rules", rules, "--root", root) //nolint:noctx,gosec // the repo's pinned tool
	c.Dir = repo
	c.Env = testkit.Clean(os.Environ())
	out, err := c.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		return ee.ExitCode(), string(out)
	case err != nil:
		t.Fatalf("hatch runs: %v\n%s", err, out)
	}
	return 0, string(out)
}

// A go-proc start of git from a package the rules do not give git is found,
// though no os/exec is imported there: what the import list alone misses.
func TestHatchRunsFindsAPlantedGoProcStart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":   "module example.com/p\n\ngo 1.27\n",
		"a/a.go":   "package a\n\nimport \"github.com/birdtable/go-proc/proc\"\n\nvar C = proc.Cmd{Path: \"/usr/bin/git\"}\n",
		"b/b.go":   "package b\n\nimport \"os/exec\"\n\nvar C = exec.Command(\"git\")\n",
		"runs.txt": "git b\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}} {
		c := exec.Command("git", args...) //nolint:noctx,gosec // a temp folder's own repo, its arguments the test's
		c.Dir, c.Env = dir, testkit.Clean(os.Environ())
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	code, out := hatchRuns(t, filepath.Join(dir, "runs.txt"), dir)
	if code != 1 || !strings.Contains(out, "package a starts git, which only b may start") {
		t.Errorf("hatch runs on a planted go-proc start of git exits %d:\n%s", code, out)
	}
}
