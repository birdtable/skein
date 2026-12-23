package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// windows-tests.yml starts by hand alone and is one call of birdtable/ci's go-flake-hunt, on Windows,
// with no step of its own: the task windows-tests runs the list, and every package is held to a
// passing test.
//
// What it costs when this fails: own-ci refuses a run step, and that alone made a green drain red;
// or a package whose tests all skip on Windows reads as green there.
func TestTheWindowsWorkflowIsByHandAndOneCall(t *testing.T) {
	t.Parallel()
	wf := readRepoFile(t, ".github/workflows/windows-tests.yml")
	if got := ciTriggers(wf); len(got) != 1 || got[0] != "workflow_dispatch" {
		t.Errorf("windows-tests.yml starts on %v, want workflow_dispatch alone", got)
	}
	jobs := ciJobs(wf)
	if len(jobs) != 1 || ciKey(jobs["windows"], "uses") != "birdtable/ci/.github/workflows/go-flake-hunt.yml@main" {
		t.Errorf("windows-tests.yml's jobs are %d, want windows alone, a call of go-flake-hunt.yml", len(jobs))
	}
	for _, want := range []string{
		"\n      task: windows-tests\n", "\n      packages: ${{ inputs.packages }}\n", "\n      every-package: true\n",
		"\n      systems: '[\"windows-latest\"]'\n", "\n      prepare: .github/ci/prepare.sh\n",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("windows-tests.yml lacks %q", want)
		}
	}
	for _, bad := range []string{"run:", "steps:", "runs-on:", "continue-on-error"} {
		if strings.Contains(wf, "\n    "+bad) || strings.Contains(wf, " "+bad+" ") {
			t.Errorf("windows-tests.yml holds %q, want the call alone", bad)
		}
	}
	task := ciTaskBlock(t, "windows-tests")
	for _, want := range []string{".CI_TEST_JSON", ".CI_PKGS", ".CI_TEST_TIMEOUT", "{{.GATE}} windows-tests ", "gate/windows.txt"} {
		if !strings.Contains(task, want) {
			t.Errorf("task windows-tests lacks %q", want)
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
