package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Test (B-721): a branch push runs the repo's own checks, every test of a package the push
// reaches, and skips a slow row's tests only while none of their paths changed. Three of the
// five red drains of 10 Dec were such checks of a few seconds that no push ran: the gate's
// test of the Taskfile, and the change files' test.
//
// What it costs when this fails: a check of seconds shows red only in the drain's hosted proof,
// and the whole drain is split and run again.
func TestTheRepoChecksSkipOnlyASlowRowNoChangedPathNames(t *testing.T) {
	t.Parallel()
	rows, err := repoRows("# a comment\n" +
		"runs\t./repo\t*\n" +
		"runs\t./gate\tTaskfile.yml gate/\n" +
		"slow\t./repo\tTestSlowA|TestSlowB\tgo.mod tools/\n" +
		"slow\t./repo\tTestSlowC\t*.go\n" +
		"slow\t./gate\tTestDrives\tinternal/tooling/gate/\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		paths []string
		want  [][2]string
	}{
		{nil, nil},
		{[]string{"README.md"}, [][2]string{{"./repo", "TestSlowA|TestSlowB|TestSlowC"}}},
		{[]string{"internal/x/y.go"}, [][2]string{{"./repo", "TestSlowA|TestSlowB"}}},
		{[]string{"tools/task.mod", "a.go"}, [][2]string{{"./repo", ""}}},
		{[]string{"gate/members.yaml"}, [][2]string{{"./repo", "TestSlowA|TestSlowB|TestSlowC"}, {"./gate", "TestDrives"}}},
		{[]string{"internal/tooling/gate/x.go"}, [][2]string{{"./repo", "TestSlowA|TestSlowB"}}},
	} {
		if got := repoRuns(rows, c.paths); !slices.Equal(got, c.want) {
			t.Errorf("a push of %v runs %v, want %v", c.paths, got, c.want)
		}
	}
	for _, bad := range []string{"runs\trepo\t*", "runs\t./repo", "slow\t./repo\t\tgo.mod", "slow\t./repo\tTestA\t ", "skip\t./repo\t*"} {
		if _, err := repoRows(bad); err == nil {
			t.Errorf("the row %q is read, want refused", bad)
		}
	}
}

// Test (B-721): the table's slow rows name tests that exist, in the package they name, so a
// renamed test is never skipped by a name that no longer matches it; and the three checks of
// 10 Dec's red drains run on a push of the paths they read.
//
// What it costs when this fails: a slow row skips nothing it names, or a push of the Taskfile or
// a change file runs none of the checks the drain then fails on.
// The licence pair is the repo-checks member's longest (24 s): a change of the module graph, the
// Taskfile or the gate's code runs it, and one of the repo's own tests or the workflows skips it.
//
// What it costs when this fails: a push that changes go.mod skips the licence check, or every
// push of a repo test pays 24 s for a check it did not touch.
func TestTheLicencePairRunsOnTheModuleGraphAndSkipsARepoTestPush(t *testing.T) {
	t.Parallel()
	rows, err := repoRows(read(t, "gate/repotests.txt"))
	if err != nil {
		t.Fatal(err)
	}
	pair := "TestTheLicencesAreReadOnEveryTargetTheReleaseBuilds|TestALicenceOffTheListStopsTheRelease"
	skipped := func(paths ...string) bool {
		for _, r := range repoRuns(rows, paths) {
			if r[0] == "./internal/tooling/repo" && strings.Contains(r[1], pair) {
				return true
			}
		}
		return false
	}
	for _, p := range []string{"go.mod", "go.sum", "tools/go-licenses.mod", "Taskfile.yml", "gate/budgets.yaml", ".goreleaser.yaml", "internal/tooling/gate/notices.go"} {
		if skipped(p) {
			t.Errorf("a push of %s skips the licence pair", p)
		}
	}
	for _, p := range []string{"internal/tooling/repo/release_test.go", ".github/workflows/test.yml", "gate/tempdirs.txt"} {
		if !skipped(p) {
			t.Errorf("a push of %s runs the licence pair", p)
		}
	}
}

func TestTheRepoChecksTableNamesRealTestsAndRunsTheDrainsReds(t *testing.T) {
	t.Parallel()
	rows, err := repoRows(read(t, "gate/repotests.txt"))
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string]string{}
	for _, r := range rows {
		if _, ok := funcs[r.pkg]; ok {
			continue
		}
		files, err := filepath.Glob(filepath.Join(root(t), filepath.FromSlash(r.pkg), "*_test.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("the row's package %s has no test file (%v)", r.pkg, err)
		}
		var b strings.Builder
		for _, f := range files {
			text, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			b.Write(text)
		}
		funcs[r.pkg] = b.String()
	}
	for _, r := range rows {
		for name := range strings.SplitSeq(r.tests, "|") {
			if name != "" && !regexp.MustCompile(`(?m)^func `+regexp.QuoteMeta(name)+`\(t \*testing\.T\)`).MatchString(funcs[r.pkg]) {
				t.Errorf("the slow row of %s names %s, which is not a test of it", r.pkg, name)
			}
		}
	}
	runs := func(path, pkg, test string) {
		t.Helper()
		for _, r := range repoRuns(rows, []string{path}) {
			if r[0] == pkg && !slices.Contains(strings.Split(r[1], "|"), test) {
				return
			}
		}
		t.Errorf("a push of %s does not run %s's %s", path, pkg, test)
	}
	runs("Taskfile.yml", "./internal/tooling/gate", "TestTheGateCallsNoScriptAndNoPOSIXTool")
	none := func(path string) {
		t.Helper()
		for _, r := range repoRuns(rows, []string{path}) {
			if r[0] == "./internal/tooling/repo" {
				t.Errorf("a push of %s runs tooling/repo's checks, which only a change of what the gate is built from does", path)
			}
		}
	}
	for _, path := range []string{"gate/members.yaml", ".github/workflows/test.yml", "go.mod", "tools/task.mod", "hooks/pre-push", "internal/tooling/repo/changelog_test.go"} {
		runs(path, "./internal/tooling/repo", "TestTheChangelogIsChangiesMergeOfItsFiles")
	}
	for _, path := range []string{"internal/cli/cmd/start.go", "internal/adapters/forge/github/runlog.go", "docs/commands.md", ".changes/unreleased/20261210-000000.yaml", "README.md"} {
		none(path)
	}
}

// A push that changes the gate's code and the Taskfile runs tooling/repo's tests and the gate's, 141 s and
// 300 s alone at load 12, and ran them one after the other: 357 s. task repo-checks starts each package's
// run at once, each held to 4 cores unless GOMAXPROCS is set, and is red when any is.
//
// What it costs when this fails: such a push takes the sum of its packages' time and not the longest's,
// or a red package is missed behind a green one.
func TestTaskRepoChecksRunsItsPackagesSideBySideAndIsRedWhenAnyIs(t *testing.T) {
	t.Parallel()
	block := taskBlock(read(t, "Taskfile.yml"), "repo-checks")
	for _, want := range []string{"GOMAXPROCS=${GOMAXPROCS:-4} ", `"$pkg" & p="$p $!"`, `wait "$i" || f=1`, "exit $f"} {
		if !strings.Contains(block, want) {
			t.Errorf("task repo-checks has no %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, `"$pkg" || exit 1`) {
		t.Errorf("task repo-checks still runs its packages one after the other:\n%s", block)
	}
}
