package repo

// R8: launchers and runtimes each go through one interface. Nothing else
// runs a program: gate/runs.txt names, program by program, the packages that
// start each, and `hatch runs` (runs_test.go) judges the tree against it, the
// starts it reads and the sites where it cannot see the program. os/exec is imported only by a package on one of its
// rows, or one execUnread names. A test file may run what it likes: it never
// ships.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gitWrites are the git subcommands that change a repository, its refs or a
// worktree, which internal/adapters/git must not name: its writes are
// `clone` and `worktree add`, `merge`
// only as `merge --ff-only`, `commit` only as newFleetCommit, `config` only as `config --local core.bare false`, the roster clone's fast-forward (the
// operator's ruling of 29 Oct, option A, on #657:
// https://github.com/birdtable/skein/issues/657#issuecomment-6499019217),
// and `remove` only as `worktree remove --`, never forced (R3).
var gitWrites = []string{"remove", "push", "checkout", "switch", "reset", "clean", "prune", "move", "rm", "commit", "merge", "rebase",
	"fetch", "pull", "branch", "tag", "update-ref", "config", "gc", "stash", "restore", "init", "lock", "unlock", "repair", "--force", "-f"}

// worktreeRemove is the one form a remove may take there: the words of
// git worktree remove, then the folder after --, with nothing between that
// could force it.
const worktreeRemove = `"worktree", "remove", "--"`

// coreBare is the one form a config write may take there: core.bare set
// back to false in the clone's own config, for a fleet clone with a work
// tree that a repo's hook wrote bare (UnflipBare). No other key, no other
// value, no other file.
const coreBare = `"config", "--local", "core.bare", "false"`

// newFleetCommit is the one form a commit may take there, and the one place
// it may stand: a new fleet's own files, on a person's key in the app, with their
// hooks and their signing (operator, 23 Dec 2026). No amend, no --no-verify and no
// path or -a that would take more than its own index holds.
const newFleetCommit = `r.run(ctx, index, "commit", "--quiet", "-m", c.Message)`

// ffOnly is the one form a merge may take there, argument for argument:
// FastForwardArgv's (#663's review: "merge", "--ff-only", "--no-ff" passed
// a check that read the first two only).
const ffOnly = `"merge", "--ff-only", "--no-overwrite-ignore", "--quiet", "refs/remotes/origin/"+branch)`

// writesBeyondAdd is each string literal in src that names a git write
// other than clone, worktree add, merge --ff-only and worktree remove, and
// each of the first three it lacks.
func writesBeyondAdd(src string) []string {
	var out []string
	for _, w := range gitWrites {
		n := strings.Count(src, `"`+w+`"`)
		switch w {
		case "merge":
			n -= strings.Count(src, ffOnly)
		case "remove":
			n -= strings.Count(src, worktreeRemove)
		case "config":
			n -= strings.Count(src, coreBare)
		case "commit":
			n -= min(strings.Count(src, newFleetCommit), 1)
		}
		if n > 0 {
			out = append(out, w)
		}
	}
	if !strings.Contains(src, ffOnly) {
		out = append(out, "no merge --ff-only")
	}
	if !strings.Contains(src, `"worktree", "add"`) {
		out = append(out, "no worktree add")
	}
	if !strings.Contains(src, `"clone"`) {
		out = append(out, "no clone")
	}
	return out
}

// What it costs when this fails: skein resets, merges, pushes or forces a
// remove in a repository, where it was let clone, add a worktree,
// fast-forward its roster's clone and take away a clean worktree, and
// nothing else (R3, R8).
func TestTheGitAdapterRunsOnlyCloneAndWorktreeAdd(t *testing.T) {
	ff := `append(x, "merge", "--ff-only", "--no-overwrite-ignore", "--quiet", "refs/remotes/origin/"+branch)`
	if got := writesBeyondAdd(`args := []string{"clone", "worktree", "add", "-b"}; ` + ff + `; _ = []string{"worktree", "remove", "--"}`); len(got) != 0 {
		t.Fatalf("a worktree remove is read as %v", got)
	}
	for planted, want := range map[string][]string{
		`_ = []string{"remove"}`:                                   {"remove"},
		`_ = []string{"worktree", "remove", "--force"}`:            {"remove", "--force"},
		`_ = []string{"worktree", "remove", "-f", "--"}`:           {"remove", "-f"},
		`_ = []string{"worktree", "prune"}`:                        {"prune"},
		`_ = []string{"config", "--local", "core.bare", "true"}`:   {"config"},
		`_ = []string{"config", "--global", "core.bare", "false"}`: {"config"},
		`_ = []string{"config", "--local", "core.hooksPath", "x"}`: {"config"},
		`_ = []string{"commit", "-a", "-m", "x"}`:                  {"commit"},
		`r.run(ctx, index, "commit", "--no-verify", "-m", "x")`:    {"commit"},
		newFleetCommit + `; ` + newFleetCommit:                     {"commit"},
		newFleetCommit + `; _ = []string{"push"}`:                  {"push"},
	} {
		if got := writesBeyondAdd(`args := []string{"clone", "worktree", "add", "-b"}; ` + ff + `; ` + planted); !slices.Equal(got, want) {
			t.Fatalf("a planted %s is read as %v, want %v", planted, got, want)
		}
	}
	for _, planted := range []string{`_ = []string{"merge", "--no-ff"}`, `_ = []string{"merge", "--ff-only", "--no-ff"}`, `_ = []string{"merge", "--ff-only", "-s", "ours"}`} {
		if got := writesBeyondAdd(`args := []string{"clone", "worktree", "add"}; ` + ff + `; ` + planted); !slices.Equal(got, []string{"merge"}) {
			t.Fatalf("a planted merge %s is read as %v", planted, got)
		}
	}
	dir := filepath.Join("..", "..", "adapters", "git")
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no source in %s: %v", dir, err)
	}
	var src strings.Builder
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) //nolint:gosec // a tracked source file
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	if got := writesBeyondAdd(src.String()); len(got) > 0 {
		t.Errorf("internal/adapters/git names %s: its writes are git clone, git worktree add, git merge --ff-only, git worktree remove, never forced, and the one git commit of a new fleet's files", strings.Join(got, ", "))
	}
}
