package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// These tests hold what testsel and tooling/repo's selection tests held before
// B2 put the selection in the Taskfile: gta's REACHED and the policy's
// PKGS, CACHEABLE and UNCACHED, read in a fixture repository of a module named
// as skein is.

// reachRepo is fixtureRepo with more on main: a test in internal/c planted to
// fail; a fixture of internal/c's tests under testdata; a page internal/a
// embeds; the view's web package, which embeds the built page under dist; the
// command package whose tests hold the README's pictures; the page's source
// under site/; an adapter; a package the machine-reads list names; and one
// with a test file under the build constraint machine.
func reachRepo(t *testing.T) plant {
	t.Helper()
	p := fixtureRepo(t)
	for name, text := range map[string]string{
		"internal/c/planted_test.go":                         "package c\n\nimport \"testing\"\n\nfunc TestPlanted(t *testing.T) { t.Fatal(\"planted\") }\n",
		"internal/c/testdata/rows.json":                      "[]\n",
		"internal/c/testdata/deep/a.txt":                     "a\n",
		"internal/a/page.go":                                 "package a\n\nimport _ \"embed\"\n\n//go:embed page.html\nvar Page string\n",
		"internal/a/page.html":                               "<p>a</p>\n",
		"internal/surfaces/view/web/web.go":                  "package web\n\nimport \"embed\"\n\n//go:embed all:dist\nvar Dist embed.FS\n",
		"internal/surfaces/view/web/dist/index.html":         "<p>the page</p>\n",
		"internal/cli/cmd/cmd.go":                            "package cmd\n",
		"internal/cli/cmd/screens_test.go":                   "package cmd\n\n// It draws the README's pictures.\n",
		"site/src/pages/index.astro":                         "<p>the page</p>\n",
		"internal/adapters/proc/proc.go":                     "package proc\n",
		"internal/d/d.go":                                    "package d\n",
		"internal/tooling/repo/testdata/machine-reads/d.txt": "# package internal/d\n",
		"internal/e/e.go":                                    "package e\n",
		"internal/e/e_test.go":                               "//go:build machine\n\npackage e\n",
	} {
		write(t, p.dir, name, text)
	}
	p.git(t, "add", "-A")
	p.git(t, "commit", "-q", "-m", "more of the fixture")
	return p
}

// goIn runs go in the plant, as a test's own go.
func goIn(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	return isolate.Exec(t, dir, testkit.Clean(os.Environ()), "", "go", args...)
}

// selected is what task select prints in the plant, below the module.
func selected(t *testing.T, p plant, vars ...string) []string {
	t.Helper()
	out, code := p.run(t, nil, "select", append([]string{"BASE=main"}, vars...)...)
	if code != 0 {
		t.Fatalf("task select %v: exit %d\n%s", vars, code, out)
	}
	var pkgs []string
	for l := range strings.SplitSeq(out, "\n") {
		if s, ok := strings.CutPrefix(l, "[select] "); ok {
			pkgs = append(pkgs, strings.TrimPrefix(strings.TrimSpace(s), mod+"/"))
		}
	}
	return pkgs
}

// The planted-failure control for test selection (#181): a change to
// internal/a reaches a and what imports it, and not internal/c, whose test is
// planted to fail, so go test of the selection passes. The same change under
// TESTALL selects c too, and that run fails. A selection that hid a failure it
// could not reach is the point; one that hid a failure it could reach would
// have c in it.
//
// What it costs when this fails: a gate that skips tests either runs them all
// still (no saving), or runs none that could fail (a red tree goes up).
func TestTestSelectionSkipsAPlantedFailureItCannotReach(t *testing.T) {
	t.Parallel()
	p := reachRepo(t)
	p.git(t, "checkout", "-q", "-b", "a", "main")
	write(t, p.dir, "internal/a/a.go", "package a\n\n// changed\n")
	p.git(t, "commit", "-q", "-am", "a change to a")

	pkgs := selected(t, p)
	if !slices.Contains(pkgs, "internal/a") || slices.Contains(pkgs, "internal/c") {
		t.Fatalf("a change to internal/a selected %v: want internal/a and not internal/c", pkgs)
	}
	run := func(pkgs []string) (string, int) {
		args := []string{"test", "-count=1"}
		for _, q := range pkgs {
			args = append(args, "./"+q)
		}
		return goIn(t, p.dir, args...)
	}
	if out, code := run(pkgs); code != 0 {
		t.Errorf("the selected run failed, though internal/c's test is not in it: exit %d\n%s", code, out)
	}
	all := selected(t, p, "TESTALL=1")
	if !slices.Contains(all, "internal/c") {
		t.Fatalf("TESTALL selected %v, without internal/c", all)
	}
	if out, code := run(all); code == 0 || !strings.Contains(out, "planted") {
		t.Errorf("the run of every package passed, though internal/c's test is planted to fail: exit %d\n%s", code, out)
	}
}

// A branch push runs the fast members alone, static checks that take
// seconds, with no slot and no test (the operator's ruling of 5 Dec:
// commit and push run only static checks; the tests run once, in the drain
// proof): the commit tier's, then whether the clone is armed, R7's names in
// the messages, the merges' subjects, the register's placeholders, the goldens' tickets, a raised
// limit's reason, the test files' bare temp folders, the secrets and lint over
// the diff. The tests, the acceptance suite, the cross build, go mod verify, the OS-code scan, the goldens,
// the page and the rest are full: the push to main's, and the verify tier's,
// proven once on the drain. No fast member takes the heavy-test slot or runs
// race, and a branch push's tier takes no check slot where machine.toml
// declares one; the push to main's does.
//
// What it costs when this fails: a branch push grows back to minutes, or
// waits behind the drain's check for the machine's slot.
func TestABranchPushRunsOnlyTheFastGates(t *testing.T) {
	t.Parallel()
	ms, err := gatefile.Members(filepath.Join(root(t), "gate", "members.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	fast := fastMembers(ms)
	want := []string{"markers", "fmt", "secrets-staged", "armed", "names", "merge-subjects", "register-placeholder", "golden-ticket", "budget-rise",
		"repo-checks", "new-tests", "tempdirs", "os-files", "secrets", "lint", "actionlint"}
	if !slices.Equal(fast, want) {
		t.Errorf("a branch push runs %v, want %v", fast, want)
	}
	taskfile := read(t, "Taskfile.yml")
	for _, m := range ms {
		if !slices.Contains(fast, m.ID) {
			continue
		}
		b := taskBlock(taskfile, m.Run)
		if b == "" {
			t.Errorf("member %s runs task %s, which the Taskfile does not hold", m.ID, m.Run)
			continue
		}
		if strings.Contains(b, "HEAVYJOB") || strings.Contains(b, " -race ") {
			t.Errorf("task %s, a branch push's member, takes the heavy-test slot or runs race:\n%s", m.Run, b)
		}
	}

	// The tier: on a machine that declares both slots, a branch push's pre-push takes none,
	// and the push to main's takes check.
	p := newPlant(t, spec{})
	env := pushEnv(fakeSkein(t, filepath.Join(t.TempDir(), "log")))
	branch, code := p.run(t, env, "--dry", "--verbose", "pre-push")
	if code != 0 || strings.Contains(branch, " job check -- ") || strings.Contains(branch, " job heavy-test -- ") {
		t.Errorf("a branch push's pre-push takes a slot (exit %d)\n%s", code, branch)
	}
	if out, code := p.run(t, append(env, "HATCH_HOOK_FULL=1"), "--dry", "--verbose", "pre-push"); code != 0 || !strings.Contains(out, " job check -- ") {
		t.Errorf("the control: the push to main's pre-push does not take the check slot (exit %d)\n%s", code, out)
	}
}

// fastMembers are the ids of the members a branch push runs, in the members
// file's order: the commit tier's and the push tier's not marked full.
func fastMembers(ms []gatefile.Member) []string {
	var out []string
	for _, m := range ms {
		if m.Tier == "pre-commit" || (m.Tier == "pre-push" && !m.Full) {
			out = append(out, m.ID)
		}
	}
	return out
}

// testKinds are the kinds of member that run a test or build the program.
func testKinds() []string {
	return []string{"tests", "build", "types", "generated", "fuzz"}
}

// testsOnABranchPush is each member of ms a branch push runs that runs a test or a build: by
// its kind, or by its task in taskfile running go test, hatch tests or npm.
func testsOnABranchPush(ms []gatefile.Member, taskfile string) []string {
	var out []string
	fast := fastMembers(ms)
	for _, m := range ms {
		b := taskBlock(taskfile, m.Run)
		if slices.Contains(fast, m.ID) && (slices.Contains(testKinds(), m.Kind) ||
			strings.Contains(b, "go test") || strings.Contains(b, "{{.HATCH}} tests") || strings.Contains(b, "{{.NPM}}")) {
			out = append(out, m.ID)
		}
	}
	return out
}

// Test (the operator's ruling of 5 Dec, after the test-cycle study): commit and push
// run only static checks that take seconds; the tests run once, in the drain proof. The one
// test members a branch push runs are repo-checks, the repo's own checks of its files, which
// take seconds and were the drains' reds on 10 Dec (B-721), and new-tests, the tests the branch
// itself adds or changes, ten shuffled runs each, so a test's first trial is not the drain's.
// A branch push runs no other member
// that runs a test or builds the program, and every member it leaves to the full push is in
// the verify tier, which e2e's proof runs. The drive takes full off the tests member, and a
// branch push runs it again.
//
// What it costs when this fails: a branch push runs tests again, minutes at load on a machine
// of fifty sessions, for a tree the drain proof tests once anyway.
func TestABranchPushRunsNoTest(t *testing.T) {
	t.Parallel()
	taskfile, text := read(t, "Taskfile.yml"), read(t, "gate/members.yaml")
	members := func(text string) []gatefile.Member {
		t.Helper()
		ms, err := gatefile.Members(write(t, t.TempDir(), "members.yaml", text))
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	ms := members(text)
	if got := slices.DeleteFunc(testsOnABranchPush(ms, taskfile), func(id string) bool { return id == "repo-checks" || id == "new-tests" }); len(got) > 0 {
		t.Errorf("a branch push runs %v, each a test or a build: mark it full: true", got)
	}
	verify := taskBlock(taskfile, "tier-verify")
	for _, m := range ms {
		if m.Tier == "pre-push" && m.Full && !regexp.MustCompile(`[\[ ]`+regexp.QuoteMeta(m.ID)+`[,\]]`).MatchString(verify) {
			t.Errorf("%s is left to the full push but is not in tier-verify, so no proof runs it", m.ID)
		}
	}
	row := regexp.MustCompile(`(?m)^  - \{id: tests, tier: pre-push,.*$`).FindString(text)
	if !strings.Contains(row, ", full: true") {
		t.Fatalf("no tests row marked full for the drive to change: update the drive\n%s", row)
	}
	drive := strings.Replace(text, row, strings.Replace(row, ", full: true", "", 1), 1)
	if got := testsOnABranchPush(members(drive), taskfile); !slices.Contains(got, "tests") {
		t.Errorf("the drive, tests without full: a branch push runs %v, without tests, so the test cannot tell", got)
	}
}

// A path in a package's folder that is not Go selects its package, and what
// imports it where the package builds it: a fixture its tests read
// under testdata, at any depth, its own tests alone; a file it embeds, in its
// folder or below, the package and its importers. The paths are not Go, so a
// selector that went by .go files alone would skip the tests that read them.
//
// What it costs when this fails: a golden or a fixture changes, the push
// gate runs no test that reads it, and the break is found by the next
// change to the package's code.
func TestAChangedTestdataOrEmbedSelectsItsPackage(t *testing.T) {
	t.Parallel()
	p := reachRepo(t)
	for _, c := range []struct {
		name, path string
		want, not  []string
	}{
		{"a fixture of a package's tests", "internal/c/testdata/rows.json", []string{"internal/c"}, []string{"internal/a"}},
		{"a fixture deep in testdata", "internal/c/testdata/deep/a.txt", []string{"internal/c"}, []string{"internal/a"}},
		{"an embedded page, and its importers", "internal/a/page.html", []string{"internal/a", "internal/b", "cmd/skein"}, []string{"internal/c"}},
		{"a page embedded from below", "internal/surfaces/view/web/dist/index.html", []string{"internal/surfaces/view/web"}, []string{"internal/a", "internal/c"}},
	} {
		got := p.change(t, "b"+strings.NewReplacer("/", "-", ".", "-").Replace(c.path), c.path, "changed\n")
		for _, w := range c.want {
			if !slices.Contains(got, w) {
				t.Errorf("%s: a change to %s did not select %s: %v", c.name, c.path, w, got)
			}
		}
		for _, n := range c.not {
			if slices.Contains(got, n) {
				t.Errorf("%s: a change to %s selected %s, which it does not reach: %v", c.name, c.path, n, got)
			}
		}
	}
}

// A change to the page's source reaches the Go test that holds the README's
// pictures current (internal/cli/cmd) and the package that carries the built
// page (internal/surfaces/view/web), so a page-only push cannot pass the push and fail
// at verify (#181). No Go file names site/, so gta alone sees nothing.
//
// What it costs when this fails: stale pictures in the README are found at
// task verify, minutes later, not at the push.
func TestAPageChangeReachesTheTestOfTheREADMEsScreens(t *testing.T) {
	t.Parallel()
	p := reachRepo(t)
	got := p.change(t, "page", "site/src/pages/index.astro", "<p>a new page</p>\n")
	for _, w := range []string{"internal/cli/cmd", "internal/surfaces/view/web"} {
		if !slices.Contains(got, w) {
			t.Errorf("a page change did not select %s: %v", w, got)
		}
	}
	// The control: what the page does not reach stays out.
	if slices.Contains(got, "internal/c") {
		t.Errorf("a page change selected internal/c: %v", got)
	}
}

// A selection of two packages or more is one command naming them all: go list
// prints a package a line, and so may gta, and a member that writes REACHED or
// PKGS into its line as it is ends the command at the first package and runs
// the next as a program of its own (e2e's proof-go: race.json held cmd/skein
// alone, and the rest exited 127). Each member that names the selection is
// read from a dry run over a change that reaches several packages, and under
// TESTALL, as proof-go and the release run them.
//
// What it costs when this fails: race and the head check run the first
// package the change reaches and none of the rest, and the shell says the
// second is "command not found" in a log nobody reads.
func TestASelectionOfManyPackagesIsOneCommand(t *testing.T) {
	t.Parallel()
	p := reachRepo(t)
	got := p.change(t, "many", "internal/a/a.go", "package a\n\n// changed\n")
	if !slices.Contains(got, "internal/a") || !slices.Contains(got, "internal/b") {
		t.Fatalf("a change to internal/a selected %v: the control wants internal/a and internal/b", got)
	}
	for _, c := range []struct {
		task, mark string
		vars       []string
	}{
		{"tests", " -timeout ", nil},
		{"race", " -race -count=1 ", []string{"FULL=1"}},
		{"head-check", "FAIL -count=1 -timeout 240s ", []string{"AGENT=builder-2", "PR=#1"}},
		{"head-check", " -race -count=1 ", []string{"AGENT=builder-2", "PR=#1"}},
		// TESTALL, as proof-go and the release run race: PKGS is go list ./..., a package a line.
		{"tests", " -timeout ", []string{"TESTALL=1"}},
		{"race", " -race -count=1 ", []string{"FULL=1", "TESTALL=1"}},
		{"head-check", "FAIL -count=1 -timeout 240s ", []string{"AGENT=builder-2", "PR=#1", "TESTALL=1"}},
		{"head-check", " -race -count=1 ", []string{"AGENT=builder-2", "PR=#1", "TESTALL=1"}},
	} {
		out, code := p.run(t, nil, "--dry", append([]string{"--verbose", c.task, "BASE=main"}, c.vars...)...)
		if code != 0 {
			t.Errorf("task %s %v --dry: exit %d\n%s", c.task, c.vars, code, out)
			continue
		}
		line := ""
		for l := range strings.SplitSeq(out, "\n") {
			if strings.Contains(l, c.mark) && strings.Contains(l, mod+"/internal/") {
				line = l
				break
			}
		}
		if line == "" {
			t.Errorf("task %s %v: no line runs the selection\n%s", c.task, c.vars, out)
			continue
		}
		for _, w := range []string{mod + "/internal/a", mod + "/internal/b"} {
			if !regexp.MustCompile(regexp.QuoteMeta(w) + `(\s|$|\))`).MatchString(line) {
				t.Errorf("task %s %v: the line that runs the selection does not name %s:\n%s", c.task, c.vars, w, line)
			}
		}
	}
}

// lists is what the plant's Taskfile makes of PKGS, CACHEABLE and UNCACHED
// over every package (TESTALL, go list ./...), below the module.
func lists(t *testing.T, p plant) (pkgs, cacheable, uncached []string) {
	t.Helper()
	out, code := p.run(t, nil, "show-lists", "BASE=main", "TESTALL=1")
	if code != 0 {
		t.Fatalf("task show-lists: exit %d\n%s", code, out)
	}
	field := func(tag string) []string {
		m := regexp.MustCompile(`(?m)^(?:\[show-lists\] )?` + tag + `:(.*)$`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("show-lists printed no %s line\n%s", tag, out)
		}
		var l []string
		for f := range strings.FieldsSeq(m[1]) {
			l = append(l, strings.TrimPrefix(f, mod+"/"))
		}
		return l
	}
	return field("P"), field("C"), field("U")
}

// showLists is a planted task that prints the three lists, a line each.
const showLists = `  show-lists:
    vars: *select
    cmds:
      - 'echo "P:{{range splitArgs .PKGS | uniq}}{{.}} {{end}}"'
      - 'echo "C:{{.CACHEABLE}}"'
      - 'echo "U:{{.UNCACHED}}"'
`

// A package that opens nothing of
// the machine has a cached PASS that is a real one, so the tests member lets
// Go's cache answer for it, and tests-machine runs -count=1 for the packages
// that read the machine. Every package go list names is in one list and not
// both, except tooling/repo and the acceptance suite, which are docs-tests'
// and accept's (TestTheTestsMembersLeaveTheRepoAndAcceptanceSuitesToTheirOwn);
// and a package is in the machine list by the rule: a machine place (an
// adapter, clitest, standin), a line under tooling/repo's
// testdata/machine-reads, or a test file under the build constraint machine.
//
// What it costs when this fails: a package that reads the machine is
// answered from Go's cache, and a PASS is claimed for a run that did not
// happen; or a package that does not is run again for nothing, on every
// push; or one is in neither list and is never run.
func TestTheCacheableAndMachineListsCoverEveryPackage(t *testing.T) {
	t.Parallel()
	p := reachRepo(t)
	write(t, p.dir, "Taskfile.yml", read(t, "Taskfile.yml")+"\n"+showLists)
	pkgs, cacheable, uncached := lists(t, p)
	whole, code := goIn(t, p.dir, "list", "./...")
	if code != 0 {
		t.Fatalf("go list: exit %d\n%s", code, whole)
	}
	for w := range strings.FieldsSeq(whole) {
		if r := strings.TrimPrefix(w, mod+"/"); !slices.Contains(pkgs, r) {
			t.Errorf("go list names %s and TESTALL's PKGS does not: %v", r, pkgs)
		}
	}
	theirOwn := []string{"internal/tooling/repo", "internal/tooling/acceptance"}
	for _, q := range pkgs {
		inC, inU := slices.Contains(cacheable, q), slices.Contains(uncached, q)
		switch {
		case slices.Contains(theirOwn, q):
			if inC || inU {
				t.Errorf("%s is its own member's and is in the cacheable or the machine list", q)
			}
		case inC && inU:
			t.Errorf("%s is in both the cacheable and the machine list", q)
		case !inC && !inU:
			t.Errorf("%s is in neither the cacheable nor the machine list", q)
		}
	}
	for _, q := range []string{"internal/adapters/proc", "internal/tooling/clitest", "internal/d", "internal/e"} {
		if !slices.Contains(uncached, q) {
			t.Errorf("%s reads the machine by the rule and is not in the machine list: %v", q, uncached)
		}
	}
	for _, q := range []string{"internal/a", "internal/b", "internal/c", "cmd/skein"} {
		if !slices.Contains(cacheable, q) {
			t.Errorf("%s reads nothing of the machine and is not in the cacheable list: %v", q, cacheable)
		}
	}
}

// The cacheable list runs without -count=1, so Go's cache answers it, and the
// machine list with it, so a read of the machine is never answered from a
// cache. Read from the dry runs of tests and tests-machine over every package.
//
// What it costs when this fails: -count=1 on the cacheable list makes the
// split save nothing, and the machine list without it answers a read of the
// machine from a cache.
func TestOnlyTheMachineListRunsWithCountOne(t *testing.T) {
	t.Parallel()
	p := reachRepo(t)
	count := regexp.MustCompile(`(^|\s)-count=1(\s|$)`)
	for _, c := range []struct {
		task, pkg string
		count     bool
	}{
		{"tests", mod + "/internal/a", false},
		{"tests-machine", mod + "/internal/adapters/proc", true},
	} {
		out, code := p.run(t, nil, "--dry", "--verbose", c.task, "BASE=main", "TESTALL=1")
		if code != 0 {
			t.Errorf("task %s --dry: exit %d\n%s", c.task, code, out)
			continue
		}
		line := ""
		for l := range strings.SplitSeq(out, "\n") {
			if strings.Contains(l, " tests --timeout ") && strings.Contains(l, c.pkg) {
				line = l
				break
			}
		}
		switch {
		case line == "":
			t.Errorf("task %s runs no hatch tests line naming %s\n%s", c.task, c.pkg, out)
		case count.MatchString(line) != c.count:
			t.Errorf("task %s: -count=1 is %v on its run, want %v:\n%s", c.task, !c.count, c.count, line)
		}
	}
}
