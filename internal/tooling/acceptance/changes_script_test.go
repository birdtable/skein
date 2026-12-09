package acceptance

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// changesRun is one run of .github/scripts/changes.sh in a made-up repository whose base commit
// holds a few files and whose head changes the files in edit; it returns the switches the script
// wrote, by name.
func changesRun(t *testing.T, edit []string, env ...string) map[string]string {
	t.Helper()
	dir := isolate.TempDir(t)
	git := func(args ...string) string {
		c := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // git, with the arguments this test names
		c.Env = testkit.Clean(os.Environ())
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(f, body string) {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "a@example.com")
	git("config", "user.name", "a")
	for _, f := range []string{"docs/a.md", "internal/a/a.go", "internal/b/b.go", "go.mod", "gate/race.txt", "gate/domains.txt"} {
		body := "x\n"
		switch f {
		case "gate/race.txt":
			body = "internal/a\n"
		case "gate/domains.txt":
			body = "one internal/a\nfacts internal/b\nrepo internal/tooling/repo\ncli cmd/skein\n"
		}
		write(f, body)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	base := git("rev-parse", "HEAD")
	for _, f := range edit {
		write(f, "changed\n")
	}
	git("add", "-A")
	git("commit", "-q", "-m", "head")

	outFile := filepath.Join(dir, "out")
	c := exec.CommandContext(context.Background(), "bash", filepath.Join(repoRoot(t), ".github/scripts/changes.sh")) //nolint:gosec // the repo's own script
	c.Dir = dir
	c.Env = append(testkit.Clean(os.Environ()), "BASE="+base, "EVENT=pull_request", "GITHUB_OUTPUT="+outFile,
		// the shape task select prints: its name in colour before each package
		"SELECT=printf '[\\033[33mselect\\033[0m] %s\\n' github.com/birdtable/skein/internal/a github.com/birdtable/skein/internal/b")
	c.Env = append(c.Env, env...)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("changes.sh: %v\n%s", err, out)
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for l := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		k, v, _ := strings.Cut(l, "=")
		got[k] = v
	}
	return got
}

// A pull request runs only what its change needs: documents alone run the docs job, a Go change
// the selected packages and the race list's share of them, a change to what every package builds
// from, a drain and a label of ci:full the whole tree.
//
// What it costs when this fails: a documents-only pull request waits on the whole tree, or a Go
// change is merged having run nothing.
func TestTheChangesScriptRunsOnlyWhatTheChangeNeeds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit []string
		env  []string
		want map[string]string
	}{
		{"documents alone", []string{"docs/a.md"}, nil,
			map[string]string{"full": "false", "docs": "true", "test": "false", "static": "false", "domains": "[]", "race_parts": "[]", "systems": "false", "page": "false", "linked": "false"}},
		{"a Go change", []string{"internal/b/b.go"}, nil,
			map[string]string{"full": "false", "docs": "false", "test": "true", "static": "true", "pkgs": "./internal/a ./internal/b", "race": "./internal/a", "domains": `["one","facts"]`, "race_parts": `["one"]`, "systems": "false", "page": "false", "linked": "true"}},
		{"a Go change that reaches the repo's own tests", []string{"internal/b/b.go"},
			[]string{"SELECT=printf '[select] %s\\n' github.com/birdtable/skein/internal/b github.com/birdtable/skein/internal/tooling/repo"},
			map[string]string{"full": "false", "test": "true", "pkgs": "./internal/b ./internal/tooling/repo", "domains": `["facts","repo"]`}},
		{"the hook's own code", []string{"cmd/skein/main.go"}, nil,
			map[string]string{"full": "false", "hookgate": "true"}},
		{"a Go change outside the hook", []string{"internal/b/b.go"}, nil,
			map[string]string{"full": "false", "hookgate": "false"}},
		{"documents alone leave the hook gate", []string{"docs/a.md"}, nil,
			map[string]string{"hookgate": "false"}},
		{"a drain runs the hook gate", []string{"docs/a.md"}, []string{"HEAD_REF=drain-27a"},
			map[string]string{"hookgate": "true"}},
		{"go.mod", []string{"go.mod"}, nil,
			map[string]string{"full": "true", "test": "true", "static": "true", "domains": `["one","facts","repo","cli"]`, "systems": "true", "page": "true", "linked": "true"}},
		{"the gate", []string{"gate/race.txt"}, nil,
			map[string]string{"full": "true"}},
		{"a drain", []string{"docs/a.md"}, []string{"HEAD_REF=drain-27a"},
			map[string]string{"full": "true", "docs": "false", "test": "true"}},
		{"the merge queue", []string{"docs/a.md"}, []string{"EVENT=merge_group"},
			map[string]string{"full": "true"}},
		{"ci:full", []string{"docs/a.md"}, []string{"LABELS=bug,ci:full"},
			map[string]string{"full": "true"}},
		{"the shared changes job says full", []string{"docs/a.md"}, []string{"SCOPE=success", "SCOPE_FULL=true"},
			map[string]string{"full": "true", "test": "true"}},
		{"the shared changes job leaves it to the selection", []string{"docs/a.md"}, []string{"SCOPE=success", "SCOPE_FULL=false"},
			map[string]string{"full": "false", "docs": "true"}},
		{"the shared changes job failed", []string{"docs/a.md"}, []string{"SCOPE=failure"},
			map[string]string{"full": "true", "test": "true"}},
		{"the shared changes job gave no result", []string{"docs/a.md"}, []string{"SCOPE="},
			map[string]string{"full": "true"}},
		{"the workflows and their test alone, labelled", []string{".github/workflows/test.yml", "internal/tooling/repo/ciworkflows_test.go"}, []string{"LABELS=ci:full"},
			map[string]string{"skip": "true", "full": "false", "docs": "false", "test": "false", "static": "false", "hookgate": "false", "domains": "[]", "systems": "false"}},
		{"a drain of the workflows alone", []string{".github/workflows/test.yml"}, []string{"HEAD_REF=drain-27a"},
			map[string]string{"skip": "false", "full": "true"}},
		{"the merge queue over the workflows alone", []string{".github/workflows/test.yml"}, []string{"EVENT=merge_group"},
			map[string]string{"skip": "false", "full": "true"}},
		{"a workflow and a Go file", []string{".github/workflows/test.yml", "internal/b/b.go"}, nil,
			map[string]string{"skip": "false", "full": "true"}},
		{"a file with OS code", []string{"internal/b/b_linux.go"}, nil,
			map[string]string{"full": "false", "systems": "true"}},
		{"the page", []string{"site/a.ts"}, nil,
			map[string]string{"full": "false", "page": "true"}},
		{"a file no domain holds", []string{"packaging/a.service"}, nil,
			map[string]string{"full": "true", "test": "true", "systems": "true", "page": "true", "linked": "true"}},
		{"a package no domain holds", []string{"internal/b/b.go"},
			[]string{"SELECT=printf '[select] %s\\n' github.com/birdtable/skein/internal/new"},
			map[string]string{"full": "true"}},
		{"a selection that cannot be read", []string{"internal/b/b.go"}, []string{"SELECT=false"},
			map[string]string{"full": "true", "test": "true", "static": "true"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := changesRun(t, tc.edit, tc.env...)
			if strings.ContainsAny(got["pkgs"], "[\x1b") {
				t.Errorf("pkgs holds task's log prefix: %q", got["pkgs"])
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("%s = %q, want %q (all: %v)", k, got[k], v, got)
				}
			}
		})
	}
}

// TestTheDomainScriptPlacesEachPackage runs .github/scripts/domains.sh over a made-up package list
// and the repo's own gate/domains.txt: a domain is asked for its packages, a package no row holds
// is marked, and a change's own packages (PKGS) are placed the same way.
func TestTheDomainScriptPlacesEachPackage(t *testing.T) {
	t.Parallel()
	top := repoRoot(t)
	run := func(env ...string) string {
		c := exec.CommandContext(context.Background(), "bash", filepath.Join(top, ".github", "scripts", "domains.sh")) //nolint:gosec // the repo's own script
		c.Dir = top
		c.Env = append(testkit.Clean(os.Environ()), env...)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("domains.sh %q: %v\n%s", env, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	all := "DOMAIN_ALL=internal/cli/cmd\ninternal/surfaces/cli/ui\ninternal/surfaces/api/write\ninternal/hook\ninternal/nowhere"
	if got, want := run(all), "cli ./internal/cli/cmd\ncli ./internal/surfaces/cli/ui\nsurfaces ./internal/surfaces/api/write\nsurfaces ./internal/hook\n? ./internal/nowhere"; got != want {
		t.Errorf("placed:\n%s\nwant:\n%s", got, want)
	}
	if got, want := run(all, "DOMAIN=cli"), "./internal/cli/cmd\n./internal/surfaces/cli/ui"; got != want {
		t.Errorf("cli's packages: %q, want %q", got, want)
	}
	if got, want := run("PKGS=./internal/kernel/clock ./internal/hook", "DOMAIN=kernel"), "./internal/kernel/clock"; got != want {
		t.Errorf("a change's kernel packages: %q, want %q", got, want)
	}
}
