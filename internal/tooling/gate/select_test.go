package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// mod is the fixture's module: the Taskfile's MODULE, so its policy lines read
// the fixture as they read the clone.
const mod = "github.com/birdtable/skein"

// fixtureRepo is a plant that is a git repository of a module named as skein
// is: internal/a; internal/b, which imports it; internal/c, which does not;
// cmd/skein, which imports a; the clitest helper; an acceptance test that
// builds the binary through it; a tool that builds it from its code; a
// package whose tests read the tree with git ls-files; and lint's config.
// main holds it all.
func fixtureRepo(t *testing.T) plant {
	t.Helper()
	pkg := func(name, imports string) string {
		s := "package " + name + "\n"
		if imports != "" {
			s += "\nimport _ \"" + mod + "/" + imports + "\"\n"
		}
		return s
	}
	p := newPlant(t, spec{files: map[string]string{
		"go.mod":                              "module " + mod + "\n\ngo 1.27\n",
		"go.sum":                              "",
		"internal/a/a.go":                     pkg("a", ""),
		"internal/b/b.go":                     pkg("b", "internal/a"),
		"internal/c/c.go":                     pkg("c", ""),
		"cmd/skein/main.go":                   "package main\n\nimport _ \"" + mod + "/internal/a\"\n\nfunc main() {}\n",
		"internal/tooling/clitest/clitest.go": pkg("clitest", ""),
		"internal/tooling/acceptance/run_test.go": "package acceptance\n\nimport _ \"" + mod + "/internal/tooling/clitest\"\n",
		"internal/tooling/bench/bench.go":         "package bench\n\nimport _ \"" + mod + "/internal/tooling/clitest\"\n",
		"internal/app/tree/tree_test.go":          "package tree\n\n// Its tests run git ls-files.\n",
		".golangci.yml":                           "version: \"2\"\n",
		".goreleaser.yaml":                        "version: 2\n# the fixture\n",
		"docs/notes.md":                           "notes\n",
		"gate/exemptions.yaml":                    "format: 1\n",
		"internal/tooling/repo/exempt_test.go":    "package repo\n\n// It reads filepath.Join(\"gate\", \"exemptions.yaml\").\n",
		"rules.toml":                              "x = 1\n",
		"internal/c/c_test.go":                    "package c\n\n// It reads rules.toml at the top of the tree.\n",
		"notes.txt":                               "nobody reads this\n",
	}})
	p.git(t, "init", "-q", "-b", "main")
	p.git(t, "add", "-A")
	p.git(t, "commit", "-q", "-m", "the fixture")
	return p
}

// git runs git in the plant, as a made-up author.
func (p plant) git(t *testing.T, args ...string) {
	t.Helper()
	env := append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=dev", "GIT_AUTHOR_EMAIL=dev@example.com",
		"GIT_COMMITTER_NAME=dev", "GIT_COMMITTER_EMAIL=dev@example.com", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, code := isolate.Exec(t, p.dir, env, "", "git", args...); code != 0 {
		t.Fatalf("git %v: exit %d\n%s", args, code, out)
	}
}

// change commits an edit of path on a branch of its own from main, and is the
// packages select lists for it.
func (p plant) change(t *testing.T, branch, path, text string) []string {
	t.Helper()
	p.git(t, "checkout", "-q", "-b", branch, "main")
	f := filepath.Join(p.dir, filepath.FromSlash(path))
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	p.git(t, "commit", "-q", "-am", "a change to "+path)
	out, code := p.run(t, nil, "select", "BASE=main")
	if code != 0 {
		t.Fatalf("task select after a change to %s: exit %d\n%s", path, code, out)
	}
	var pkgs []string
	for l := range strings.SplitSeq(out, "\n") {
		if p, ok := strings.CutPrefix(l, "[select] "); ok {
			pkgs = append(pkgs, strings.TrimPrefix(strings.TrimSpace(p), mod+"/"))
		}
	}
	return pkgs
}

// Test 9 (#3450): select lists the packages a change reaches, by gta and the
// policy beside it (measured against testsel on 20 pushes): a package and its
// importers and not the rest; every package for a build input; the tests that
// read the tree for a document; and the binary's testers when the change
// reaches the binary.
//
// What it costs when this fails: a push runs every package for a one-line
// change and waits its minutes, or runs too few and a red waits for the drain.
func TestSelectListsWhatAChangeReaches(t *testing.T) {
	t.Parallel()
	p := fixtureRepo(t)
	has := func(t *testing.T, got []string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Errorf("select did not list %s: %v", w, got)
			}
		}
	}
	hasNot := func(t *testing.T, got []string, not ...string) {
		t.Helper()
		for _, n := range not {
			if slices.Contains(got, n) {
				t.Errorf("select listed %s, which the change does not reach: %v", n, got)
			}
		}
	}
	a := p.change(t, "a", "internal/a/a.go", "package a\n\n// A is new.\nconst A = 1\n")
	has(t, a, "internal/a", "internal/b", "cmd/skein", "internal/tooling/clitest", "internal/tooling/acceptance", "internal/tooling/bench")
	hasNot(t, a, "internal/c", "internal/app/tree")

	all := p.change(t, "gomod", "go.mod", "module "+mod+"\n\ngo 1.27\n\n// a comment\n")
	has(t, all, "internal/a", "internal/b", "internal/c", "cmd/skein")

	docs := p.change(t, "docs", "docs/notes.md", "more notes\n")
	has(t, docs, "internal/app/tree", "internal/tooling/register")
	hasNot(t, docs, "internal/a", "internal/c")

	// Lint's config selects no test, and a branch that changes it lints only its changed folders,
	// new lines alone: with no Go file changed there is none, the whole tree being a full push's
	// and the hosted static job's. A gate file alone is the same.
	lint := p.change(t, "lint", ".golangci.yml", "version: \"2\"\n# stricter\n")
	hasNot(t, lint, "internal/a", "internal/b", "internal/c", "cmd/skein")
	for _, branch := range []string{"lint", "gatefile"} {
		if branch == "gatefile" {
			p.change(t, "gatefile", "gate/exemptions.yaml", "format: 1\n# a lint row\n")
		}
		out, code := p.run(t, nil, "--dry", "--verbose", "lint", "BASE=main")
		if code != 0 || !strings.Contains(out, "lint: no Go file changed") {
			t.Errorf("a branch changing only %s lints the whole tree (exit %d)\n%s", branch, code, out)
		}
	}
	if out, code := p.run(t, nil, "--dry", "--verbose", "lint", "BASE=main", "FULL=1"); code != 0 || !strings.Contains(out, "lintdirs ./...)") || strings.Contains(out, "--new-from-rev") {
		t.Errorf("a full push does not lint every package and every line (exit %d)\n%s", code, out)
	}

	// Lint vets only the changed packages the tree still holds: a branch that deletes internal/c
	// whole and changes internal/b lints ./internal/b alone (#3450 B2, whose push deletes
	// testsel). The control is the same branch's CHANGED, which names internal/c.
	p.git(t, "checkout", "-q", "-b", "gone", "main")
	write(t, p.dir, "internal/b/b.go", "package b\n\nimport _ \""+mod+"/internal/a\"\n\n// more\n")
	p.git(t, "rm", "-q", "internal/c/c.go")
	p.git(t, "commit", "-q", "-am", "internal/c goes")
	if out, code := p.run(t, nil, "--dry", "--verbose", "lint", "BASE=main"); code != 0 || !strings.Contains(out, "lintdirs ./internal/b)") || strings.Contains(out, "./internal/c") {
		t.Errorf("a branch deleting internal/c: lint does not lint ./internal/b alone (exit %d)\n%s", code, out)
	}
	if !strings.Contains(gitIn(t, p.dir, "diff", "--name-only", "main...HEAD"), "internal/c/c.go") {
		t.Error("the control: the branch's diff does not name the deleted internal/c")
	}

	// A file that is not Go reaches the tests that name it (#3824): gate/exemptions.yaml reaches
	// tooling/repo's test, and a root file outside the build inputs reaches its reader alone.
	exempt := p.change(t, "exempt", "gate/exemptions.yaml", "format: 1\n# a row\n")
	has(t, exempt, "internal/tooling/repo")
	// The gate's own files reach their readers alone on a branch push, past which every package
	// misses the minute (B1's push), and every package on a full push.
	hasNot(t, exempt, "internal/a", "internal/c")
	release := p.change(t, "release", ".goreleaser.yaml", "version: 2\n")
	hasNot(t, release, "internal/a", "internal/c")
	if out, code := p.run(t, nil, "select", "BASE=main", "FULL=1"); code != 0 || !strings.Contains(out, mod+"/internal/a\n") {
		t.Errorf("a change to the gate's files on a full push does not reach every package (exit %d)\n%s", code, out)
	}
	rules := p.change(t, "rules", "rules.toml", "x = 2\n")
	has(t, rules, "internal/c")
	hasNot(t, rules, "internal/a", "internal/b", "cmd/skein")
	// The control: a root file no test names reaches none.
	notes := p.change(t, "notes", "notes.txt", "still nobody\n")
	hasNot(t, notes, "internal/a", "internal/b", "internal/c", "internal/tooling/repo")

	// A branch that merged main names only its own change, read from its fork point (#3450 fix 3b,
	// scripts/changed-paths): main's change to c, which the merge brought, reaches nothing here.
	p.git(t, "checkout", "-q", "-b", "topic", "main")
	write(t, p.dir, "internal/a/a.go", "package a\n\n// the branch's change\n")
	p.git(t, "commit", "-q", "-am", "the branch's change")
	p.git(t, "checkout", "-q", "main")
	write(t, p.dir, "internal/c/c.go", "package c\n\n// the drain's change\n")
	p.git(t, "commit", "-q", "-am", "the drain's change")
	p.git(t, "checkout", "-q", "topic")
	p.git(t, "merge", "-q", "--no-edit", "main")
	out, code := p.run(t, nil, "select", "BASE=main")
	if code != 0 || !strings.Contains(out, mod+"/internal/a") || strings.Contains(out, mod+"/internal/c\n") {
		t.Errorf("a branch that merged main: exit %d; want internal/a and not main's internal/c\n%s", code, out)
	}

	// The control: a change to c alone reaches neither a nor b nor the binary.
	c := p.change(t, "c", "internal/c/c.go", "package c\n\n// C is new.\nconst C = 1\n")
	has(t, c, "internal/c")
	hasNot(t, c, "internal/a", "internal/b", "cmd/skein", "internal/tooling/acceptance")
}

// Test (#3450 B1, #3840): the tests members never run tooling/repo or the
// acceptance suite, even when a change reaches every package. tooling/repo is
// docs-tests', and the acceptance suite is accept's. Whole, each takes past a
// test member's minute at load (B1's first push: tests-machine timed out in
// tooling/repo at load 67).
//
// What it costs when this fails: a branch push that reaches either package
// runs it whole and times out, and the push is refused for its load.
func TestTheTestsMembersLeaveTheRepoAndAcceptanceSuitesToTheirOwn(t *testing.T) {
	t.Parallel()
	p := fixtureRepo(t)
	all := p.change(t, "gomod", "go.mod", "module "+mod+"\n\ngo 1.27\n\n// a comment\n")
	if !slices.Contains(all, "internal/tooling/repo") || !slices.Contains(all, "internal/tooling/acceptance") {
		t.Fatalf("a change to go.mod reaches every package, the two among them: %v", all)
	}
	for _, id := range []string{"tests", "tests-machine"} {
		out, code := p.run(t, nil, "--dry", "--verbose", id, "BASE=main")
		if code != 0 {
			t.Fatalf("task %s --dry: exit %d\n%s", id, code, out)
		}
		for _, not := range []string{mod + "/internal/tooling/repo", mod + "/internal/tooling/acceptance"} {
			if strings.Contains(out, not+" ") || strings.Contains(out, not+"\n") {
				t.Errorf("%s runs %s\n%s", id, not, out)
			}
		}
	}
	// The control: the rest of what the change reaches runs.
	if out, _ := p.run(t, nil, "--dry", "--verbose", "tests", "BASE=main"); !strings.Contains(out, mod+"/internal/a") {
		t.Errorf("tests does not run internal/a, which the change reaches\n%s", out)
	}
}

// task select loads this module's packages and what they import, not every module's
// (tools/gtaselect.go). A package of ours is reached only from a package of ours while no
// required module requires skein.
//
// What it costs when this fails: a change reaches one of our packages through another module's,
// and select does not list it.
func TestNoRequiredModuleRequiresSkein(t *testing.T) {
	t.Parallel()
	out, code := isolate.Exec(t, root(t), nil, "", "go", "mod", "graph")
	if code != 0 {
		t.Fatalf("go mod graph: exit %d\n%s", code, out)
	}
	seen := false
	for line := range strings.Lines(out) {
		from, to, _ := strings.Cut(strings.TrimSpace(line), " ")
		seen = seen || from == mod
		if to == mod || strings.HasPrefix(to, mod+"@") {
			t.Errorf("%s requires skein", from)
		}
	}
	if !seen {
		t.Errorf("go mod graph names no requirement of %s:\n%s", mod, out)
	}
}
