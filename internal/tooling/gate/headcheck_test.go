package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// headPlant is a git repository of a module named as skein is, whose main
// holds internal/a and internal/repo, each with a passing test, with the head
// check as its one member. The head is the branch change, from main, whose
// edit of a's test is aTest (a branch named head is HEAD on a Mac's disk).
func headPlant(t *testing.T, aTest string) plant {
	t.Helper()
	test := func(pkg, body string) string {
		return "package " + pkg + "\n\nimport \"testing\"\n\nfunc TestIt(t *testing.T) {" + body + "}\n"
	}
	p := newPlant(t, spec{
		members: "  - {id: head-check, tier: on-demand, kind: tests, run: head-check, cost: 600, os: [darwin, linux, windows], net: false}\n",
		budgets: limit("head-check", 900),
		files: map[string]string{
			"go.mod":                     "module " + mod + "\n\ngo 1.27\n",
			"go.sum":                     "",
			".golangci.yml":              "version: \"2\"\n",
			".gitignore":                 "/out/\n/gate-helper\n",
			"internal/a/a.go":            "// Package a is the head's package.\npackage a\n",
			"internal/a/a_test.go":       test("a", ""),
			"internal/repo/repo_test.go": test("repo", ""),
		},
	})
	p.git(t, "init", "-q", "-b", "main")
	p.git(t, "add", "-A")
	p.git(t, "commit", "-q", "-m", "main")
	p.git(t, "checkout", "-q", "-b", "change")
	if err := os.WriteFile(filepath.Join(p.dir, "internal", "a", "a_test.go"), []byte(test("a", aTest)), 0o600); err != nil {
		t.Fatal(err)
	}
	p.git(t, "commit", "-q", "-am", "the head's change")
	return p
}

// headCheckRun runs the plant's head check against main, and is its output
// and exit.
func headCheckRun(t *testing.T, p plant) (string, int) {
	t.Helper()
	return p.run(t, nil, "head-check", "BASE=main", "AGENT=seat", "PR=#1", "HEAD_REPO=./internal/repo", "LOAD=1000")
}

// Test 12 (#3836): the head check runs a head's tiers the push leaves out,
// past a red, and prints one line: green, the tree and each tier's seconds,
// shaped as E2E's verdict line; red, each red tier by name and no tree, so a
// red head is never read as checked. A head without main's newest commit is
// refused before any tier runs.
//
// What it costs when this fails: a head whose own package is red reaches the
// drain freeze, and the drain's proof fails on a red one head carried alone
// (10 of 12 failed drain proofs on 3 Dec).
func TestTheHeadCheckNamesTheRedTierAndPrintsTheLineOnAGreenHead(t *testing.T) {
	t.Parallel()
	t.Run("red", func(t *testing.T) {
		t.Parallel()
		p := headPlant(t, ` t.Fatal("the planted red") `)
		out, code := headCheckRun(t, p)
		line := strings.TrimSpace(p.result("head-check.line"))
		if code == 0 || !regexp.MustCompile(`^HEAD-CHECK \(seat\): #1 at [0-9a-f]{40} on main [0-9a-f]{40} — red: go \(exit 1\), race \(exit 1\); lint=\d+ repo=\d+ go=\d+ race=\d+ load=\S+$`).MatchString(line) {
			t.Errorf("a head whose package fails: exit %d, line %q, want red naming go and race and no tree\n%s", code, line, out)
		}
		if p.result("hc-lint.rc") != "0\n" || p.result("hc-repo.rc") != "0\n" {
			t.Errorf("lint and repo are green on the planted red, and left %q and %q\n%s", p.result("hc-lint.rc"), p.result("hc-repo.rc"), out)
		}
	})
	t.Run("green", func(t *testing.T) {
		t.Parallel()
		p := headPlant(t, ` t.Log("a green change") `)
		out, code := headCheckRun(t, p)
		line := strings.TrimSpace(p.result("head-check.line"))
		if code != 0 || !regexp.MustCompile(`^HEAD-CHECK \(seat\): #1 at [0-9a-f]{40} on main [0-9a-f]{40} — tree [0-9a-f]{40}: lint=\d+ repo=\d+ go=\d+ race=\d+ load=\S+$`).MatchString(line) {
			t.Errorf("a green head: exit %d, line %q, want the line with its tree\n%s", code, line, out)
		}
		if !strings.Contains(out, line) {
			t.Errorf("the line is not printed:\n%s", out)
		}
	})
	t.Run("behind main", func(t *testing.T) {
		t.Parallel()
		p := headPlant(t, ` t.Log("a green change") `)
		p.git(t, "checkout", "-q", "main")
		p.git(t, "commit", "-q", "--allow-empty", "-m", "main moves on")
		p.git(t, "checkout", "-q", "change")
		out, code := headCheckRun(t, p)
		if code == 0 || !strings.Contains(out, "HEAD does not hold main: merge the newest main in first") || p.result("hc-lint.start") != "" {
			t.Errorf("a head without main's newest commit: exit %d, want refused before a tier runs\n%s", code, out)
		}
	})
}
