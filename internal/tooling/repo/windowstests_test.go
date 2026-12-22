package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// windows-tests.yml starts by hand alone, on Windows, and hands go test's own events to test-counts
// with nothing let through: no skip allowed, and every package held to a passing test.
//
// What it costs when this fails: a package whose tests all skip on Windows reads as green there, or
// a pull request waits on a Windows runner.
func TestTheWindowsWorkflowIsByHandAndLetsNoSkipThrough(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/windows-tests.yml")
	if got := ciTriggers(wf); len(got) != 1 || got[0] != "workflow_dispatch" {
		t.Errorf("windows-tests.yml starts on %v, want workflow_dispatch alone", got)
	}
	jobs := ciJobs(wf)
	if len(jobs) != 1 || ciKey(jobs["windows"], "runs-on") != "windows-latest" {
		t.Errorf("windows-tests.yml's jobs are %d, want windows alone, on windows-latest", len(jobs))
	}
	for _, want := range []string{
		"gate/windows.txt", `-timeout "${limit}s"`, "uses: birdtable/ci/actions/test-counts@main",
		"exit-status: ${{ steps.test.outputs.status }}",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("windows-tests.yml lacks %q", want)
		}
	}
	for _, bad := range []string{"allowed-skips:", "every-package:", "no-test-packages:", "continue-on-error"} {
		if strings.Contains(wf, bad) {
			t.Errorf("windows-tests.yml holds %q, which lets a package through that ran no test or skipped one", bad)
		}
	}
}

// Each row of gate/windows.txt is a limit and a package of this tree that has a test, once.
//
// What it costs when this fails: a package that moved is red on the next Windows run by hand, which
// may be weeks later, or is tested twice while another is thought listed.
func TestEveryWindowsRowIsAPackageWithTests(t *testing.T) {
	t.Parallel()
	row := regexp.MustCompile(`^[1-9][0-9]* (\./[A-Za-z0-9_./-]+)$`)
	seen := map[string]bool{}
	for i, l := range strings.Split(readRepoFile(t, "gate/windows.txt"), "\n") {
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		m := row.FindStringSubmatch(l)
		if m == nil {
			t.Errorf("gate/windows.txt line %d is not a limit in seconds and a ./ package: %q", i+1, l)
			continue
		}
		if seen[m[1]] {
			t.Errorf("gate/windows.txt names %s twice", m[1])
		}
		seen[m[1]] = true
		files, err := os.ReadDir(filepath.Join(root(t), m[1]))
		if err != nil {
			t.Errorf("gate/windows.txt line %d: %v", i+1, err)
			continue
		}
		tests := 0
		for _, f := range files {
			if strings.HasSuffix(f.Name(), "_test.go") {
				tests++
			}
		}
		if tests == 0 {
			t.Errorf("gate/windows.txt names %s, which has no test file", m[1])
		}
	}
}
