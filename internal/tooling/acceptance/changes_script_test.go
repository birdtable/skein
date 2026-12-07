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
	for _, f := range []string{"docs/a.md", "internal/a/a.go", "internal/b/b.go", "go.mod", "gate/race.txt", "gate/shards.txt"} {
		body := "x\n"
		switch f {
		case "gate/race.txt":
			body = "internal/a\n"
		case "gate/shards.txt":
			body = "1 internal/a\n1 internal/b\n2 internal/tooling/repo\n"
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
			map[string]string{"full": "false", "docs": "true", "test": "false", "static": "false", "shards": "[]"}},
		{"a Go change", []string{"internal/b/b.go"}, nil,
			map[string]string{"full": "false", "docs": "false", "test": "true", "static": "true", "pkgs": "./internal/a ./internal/b", "race": "./internal/a", "shards": "[1]"}},
		{"a Go change that reaches the repo's own tests", []string{"internal/b/b.go"},
			[]string{"SELECT=printf '[select] %s\\n' github.com/birdtable/skein/internal/b github.com/birdtable/skein/internal/tooling/repo"},
			map[string]string{"full": "false", "test": "true", "pkgs": "./internal/b ./internal/tooling/repo", "shards": "[1,2]"}},
		{"the hook's own code", []string{"cmd/skein/main.go"}, nil,
			map[string]string{"full": "false", "hookgate": "true"}},
		{"a Go change outside the hook", []string{"internal/b/b.go"}, nil,
			map[string]string{"full": "false", "hookgate": "false"}},
		{"documents alone leave the hook gate", []string{"docs/a.md"}, nil,
			map[string]string{"hookgate": "false"}},
		{"a drain runs the hook gate", []string{"docs/a.md"}, []string{"HEAD_REF=drain-27a"},
			map[string]string{"hookgate": "true"}},
		{"go.mod", []string{"go.mod"}, nil,
			map[string]string{"full": "true", "test": "true", "static": "true", "shards": "[1,2,3,4]"}},
		{"the gate", []string{"gate/race.txt"}, nil,
			map[string]string{"full": "true"}},
		{"a drain", []string{"docs/a.md"}, []string{"HEAD_REF=drain-27a"},
			map[string]string{"full": "true", "docs": "false", "test": "true"}},
		{"the merge queue", []string{"docs/a.md"}, []string{"EVENT=merge_group"},
			map[string]string{"full": "true"}},
		{"ci:full", []string{"docs/a.md"}, []string{"LABELS=bug,ci:full"},
			map[string]string{"full": "true"}},
		{"the workflows and their test alone, labelled", []string{".github/workflows/test.yml", "internal/tooling/repo/ciworkflows_test.go"}, []string{"LABELS=ci:full"},
			map[string]string{"skip": "true", "full": "false", "docs": "false", "test": "false", "static": "false", "hookgate": "false", "shards": "[]"}},
		{"a drain of the workflows alone", []string{".github/workflows/test.yml"}, []string{"HEAD_REF=drain-27a"},
			map[string]string{"skip": "false", "full": "true"}},
		{"the merge queue over the workflows alone", []string{".github/workflows/test.yml"}, []string{"EVENT=merge_group"},
			map[string]string{"skip": "false", "full": "true"}},
		{"a workflow and a Go file", []string{".github/workflows/test.yml", "internal/b/b.go"}, nil,
			map[string]string{"skip": "false", "full": "true"}},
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

// TestTheShardScriptGivesEachPackageToOneShard runs .github/scripts/shard.sh over a made-up package
// list and the repo's own gate/shards.txt: every package is in exactly one shard, a pinned one in
// its shard, and a change's own packages (PKGS) split the same way.
func TestTheShardScriptGivesEachPackageToOneShard(t *testing.T) {
	t.Parallel()
	top, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	all := "internal/tooling/gate\ninternal/tooling/repo\ninternal/cli/cmd\ninternal/tooling/acceptance\ninternal/kernel/paths\ninternal/kernel/clock\ninternal/config\ninternal/hook\ncmd/skein"
	run := func(shard, pkgs string) []string {
		c := exec.CommandContext(context.Background(), "bash", filepath.Join(top, ".github", "scripts", "shard.sh")) //nolint:gosec // the repo's own script
		c.Dir = top
		c.Env = append(testkit.Clean(os.Environ()), "SHARD="+shard, "SHARD_ALL="+all, "PKGS="+pkgs)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("shard %s: %v\n%s", shard, err, out)
		}
		return strings.Fields(string(out))
	}
	seen := map[string]string{}
	for _, shard := range []string{"1", "2", "3", "4"} {
		for _, p := range run(shard, "") {
			if prev, dup := seen[p]; dup {
				t.Errorf("%s is in shards %s and %s", p, prev, shard)
			}
			seen[p] = shard
		}
	}
	for p := range strings.FieldsSeq(all) {
		if seen["./"+p] == "" {
			t.Errorf("%s is in no shard", p)
		}
	}
	for p, want := range map[string]string{"./internal/tooling/gate": "1", "./internal/tooling/repo": "2", "./internal/cli/cmd": "3", "./internal/tooling/acceptance": "4"} {
		if seen[p] != want {
			t.Errorf("%s is in shard %q, want %s", p, seen[p], want)
		}
	}
	// A change's own packages split the same way: the pinned ones where named, each in one shard.
	picked := map[string]string{}
	for _, shard := range []string{"1", "2", "3", "4"} {
		for _, p := range run(shard, "./internal/tooling/repo ./internal/kernel/clock ./internal/hook") {
			picked[p] = shard
		}
	}
	if len(picked) != 3 || picked["./internal/tooling/repo"] != "2" {
		t.Errorf("a change's packages went to %v, want each in one shard and the repo's in 2", picked)
	}
}
