package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// newFleetRepo is a clone on main with one commit, pushed to an origin of its
// own, a person's change to a tracked file, and a new fleet's files in it.
func newFleetRepo(t *testing.T) (top, origin string) {
	t.Helper()
	root := isolate.TempDir(t)
	top, origin = filepath.Join(root, "acme"), filepath.Join(root, "origin.git")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "init", "-q", "-b", "main", top)
	for k, v := range map[string]string{"user.name": "Ada", "user.email": "ada@example.com", "core.autocrlf": "false", "commit.gpgsign": "false"} {
		gitIn(t, top, "config", k, v)
	}
	put(t, top, "main.go", "package main\n")
	gitIn(t, top, "add", "main.go")
	gitIn(t, top, "commit", "-q", "-m", "start")
	gitIn(t, top, "remote", "add", "origin", origin)
	gitIn(t, top, "push", "-q", "origin", "main")
	put(t, top, "main.go", "package main // mine\n")
	put(t, top, "skein.toml", "[fleet]\n")
	put(t, top, "docs/runs/2026-12-23.md", "# log\n")
	return top, origin
}

func put(t *testing.T, top, name, body string) {
	t.Helper()
	p := filepath.Join(top, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// hook is a hook of top's repo: testdata/hook.sh, then body, run by git's own sh.
func hook(t *testing.T, top, name, body string) {
	t.Helper()
	head, err := os.ReadFile(filepath.Join("testdata", "hook.sh"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(top, ".git", "hooks", name)
	put(t, top, ".git/hooks/"+name, string(head)+body+"\n")
	if err := os.Chmod(p, 0o700); err != nil { //nolint:gosec // a hook runs only where it may be executed
		t.Fatal(err)
	}
}

// fleetFiles is the commit of the files a new fleet wrote in top.
func fleetFiles(t *testing.T, top string) workspace.FileCommit {
	t.Helper()
	return workspace.FileCommit{Dir: top, Files: []string{"skein.toml", "docs/runs/2026-12-23.md"}, Message: "Add a skein fleet",
		Head: func(context.Context) (string, error) {
			return gitIn(t, top, "for-each-ref", "--format=%(objectname)", "refs/heads/main"), nil
		}}
}

// index is what the repo's own index holds.
func index(t *testing.T, top string) string {
	t.Helper()
	return gitIn(t, top, "ls-files", "-s")
}

// The commit holds the named files alone, under the person's own name, with
// the repo's hooks run, and nothing is pushed.
//
// What it costs when this fails: skein commits a person's half-done work,
// skips their checks, signs as someone else or publishes what they did not.
func TestACommitOfNamedFilesTakesThemAloneAndPushesNothing(t *testing.T) {
	t.Parallel()
	top, origin := newFleetRepo(t)
	pushed := gitIn(t, origin, "for-each-ref")
	hook(t, top, "pre-commit", "echo ran >> .git/hook-ran")
	if err := (Writer{}).Commit(t.Context(), fleetFiles(t, top)); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, top, "show", "--format=%an <%ae> %s", "--name-only", "HEAD"); got != "Ada <ada@example.com> Add a skein fleet\n\ndocs/runs/2026-12-23.md\nskein.toml" {
		t.Errorf("the commit is %q", got)
	}
	if got := gitIn(t, top, "status", "--porcelain"); got != "M main.go" && got != " M main.go" {
		t.Errorf("the tree is left as %q, not the person's change alone", got)
	}
	if _, err := os.Stat(filepath.Join(top, ".git", "hook-ran")); err != nil {
		t.Errorf("the repo's hook did not run: %v", err)
	}
	if got := gitIn(t, origin, "for-each-ref"); got != pushed {
		t.Errorf("origin moved from %q to %q", pushed, got)
	}
}

// What a person staged is never in the commit, even staged after the caller
// asked, and stays staged.
//
// What it costs when this fails: a race puts a person's staged work in skein's
// commit.
func TestACommitNeverTakesWhatIsStaged(t *testing.T) {
	t.Parallel()
	top, _ := newFleetRepo(t)
	gitIn(t, top, "add", "main.go")
	if err := (Writer{}).Commit(t.Context(), fleetFiles(t, top)); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, top, "show", "--format=", "--name-only", "HEAD"); strings.Contains(got, "main.go") {
		t.Errorf("the commit holds %q", got)
	}
	if got := gitIn(t, top, "diff", "--cached", "--name-only"); got != "main.go" {
		t.Errorf("what is staged after it is %q", got)
	}
}

// A repo with no commit yet takes its first from it.
func TestACommitCanBeTheFirst(t *testing.T) {
	t.Parallel()
	top := filepath.Join(isolate.TempDir(t), "acme")
	gitIn(t, filepath.Dir(top), "init", "-q", "-b", "main", top)
	gitIn(t, top, "config", "user.name", "Ada")
	gitIn(t, top, "config", "user.email", "ada@example.com")
	put(t, top, "skein.toml", "[fleet]\n")
	c := fleetFiles(t, top)
	c.Files = c.Files[:1]
	if err := (Writer{}).Commit(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, top, "status", "--porcelain"); got != "" {
		t.Errorf("after it: %q", got)
	}
}

// A hook that refuses is said in its own words, and nothing is committed or
// staged.
//
// What it costs when this fails: a person's check is passed over, or they are
// told only that git failed.
func TestAHooksRefusalOfACommitIsInItsWords(t *testing.T) {
	t.Parallel()
	top, _ := newFleetRepo(t)
	hook(t, top, "pre-commit", "echo 'no ticket named' >&2; exit 1")
	c, held := fleetFiles(t, top), index(t, top)
	head := gitIn(t, top, "rev-parse", "HEAD")
	if err := (Writer{}).Commit(t.Context(), c); err == nil || !strings.Contains(err.Error(), "no ticket named") {
		t.Errorf("it says %v", err)
	}
	if got := gitIn(t, top, "rev-parse", "HEAD"); got != head {
		t.Error("it committed past the hook")
	}
	if got := index(t, top); got != held {
		t.Errorf("the index went from %q to %q", held, got)
	}
}

// A hook that hangs, or a signing program that waits for someone, is ended at
// the limit, named, with the index as it was.
//
// What it costs when this fails: the app hangs on a prompt nobody can see, or
// leaves files staged that nobody staged.
func TestACommitThatWaitsIsEndedAndLeavesTheIndex(t *testing.T) {
	t.Parallel()
	for name, slow := range map[string]func(t *testing.T, top string){
		"hook": func(t *testing.T, top string) { t.Helper(); hook(t, top, "pre-commit", "sleep 60") },
		"signing": func(t *testing.T, top string) {
			t.Helper()
			hook(t, top, "sign", "sleep 60")
			gitIn(t, top, "config", "commit.gpgsign", "true")
			gitIn(t, top, "config", "gpg.program", filepath.ToSlash(filepath.Join(top, ".git", "hooks", "sign")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			top, _ := newFleetRepo(t)
			slow(t, top)
			c, held := fleetFiles(t, top), index(t, top)
			head := gitIn(t, top, "rev-parse", "HEAD")
			c.Limit = 5 * time.Second
			began := time.Now()
			if err := (Writer{}).Commit(t.Context(), c); !errors.Is(err, ErrCommitSlow) {
				t.Errorf("it says %v", err)
			}
			if took := time.Since(began); took > 40*time.Second {
				t.Errorf("it took %s", took)
			}
			if got := index(t, top); got != held {
				t.Errorf("the index went from %q to %q", held, got)
			}
			if got := gitIn(t, top, "rev-parse", "HEAD"); got != head {
				t.Error("it committed")
			}
			if locks, _ := filepath.Glob(filepath.Join(top, ".git", "*.lock")); len(locks) > 0 {
				t.Errorf("it left %v", locks)
			}
		})
	}
}

// A hook that hangs after the commit is made does not make it a failure.
//
// What it costs when this fails: a person is told to commit what is committed.
func TestACommitMadeBeforeItsLastHookHangsIsMade(t *testing.T) {
	t.Parallel()
	top, _ := newFleetRepo(t)
	hook(t, top, "post-commit", "sleep 60")
	c := fleetFiles(t, top)
	c.Limit = 5 * time.Second
	if err := (Writer{}).Commit(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, top, "status", "--porcelain", "skein.toml", "docs"); got != "" {
		t.Errorf("after it: %q", got)
	}
}
