package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust/trusttest"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // a test's own repository
	c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// A clone of a remote with one commit on main, and the commit.
func cloned(t *testing.T) (clone, at string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed := filepath.Join(root, "origin.git"), filepath.Join(root, "seed")
	clone = filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "a.txt"), []byte("a\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, seed, "push", "-q", "origin", "main:skein/theirs")
	gitIn(t, root, "clone", "-q", origin, clone)
	return clone, gitIn(t, clone, "rev-parse", "HEAD")
}

// Each kind of branch is added as the plan said: a new one at origin's
// default, tracking nothing; origin's, tracked; and the clone's own, with
// its commits. The clone's post-checkout hook does not run.
//
// What it costs when this fails: a new agent's push goes to main, a branch
// someone pushed is started again from main, or a repository's hook runs as
// skein's user around every guard.
func TestEachBranchIsAddedAsPlannedAndNoHookRuns(t *testing.T) {
	clone, at := cloned(t)
	ran := filepath.Join(t.TempDir(), "hook-ran")
	hook := filepath.Join(clone, ".git", "hooks", "post-checkout")
	isolate.Script(t, hook, "touch '"+filepath.ToSlash(ran)+"'\n")
	agents := filepath.Join(t.TempDir(), "agents")
	ctx := context.Background()

	gitIn(t, clone, "branch", "skein/kept")
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "on main only")
	for _, c := range []struct {
		agent, branch string
		create        bool
	}{{"new", "skein/new", true}, {"theirs", "skein/theirs", false}, {"kept", "skein/kept", false}} {
		dir := filepath.Join(agents, c.agent)
		if err := (Writer{}).WorktreeAdd(ctx, clone, dir, c.branch, workspace.Ref{Name: "origin/main", Commit: at}, c.create); err != nil {
			t.Fatalf("%s: %v", c.agent, err)
		}
		if got := gitIn(t, dir, "rev-parse", "--abbrev-ref", "HEAD"); got != c.branch {
			t.Errorf("%s is on %s, want %s", c.agent, got, c.branch)
		}
		if got := gitIn(t, dir, "rev-parse", "HEAD"); got != at {
			t.Errorf("%s is at %s, want %s", c.agent, got, at)
		}
	}
	if up := gitIn(t, filepath.Join(agents, "theirs"), "rev-parse", "--abbrev-ref", "@{upstream}"); up != "origin/skein/theirs" {
		t.Errorf("origin's branch tracks %q", up)
	}
	c := exec.Command("git", "-C", filepath.Join(agents, "new"), "rev-parse", "--abbrev-ref", "@{upstream}") //nolint:noctx // a test's own repository
	c.Env = testkit.Clean(os.Environ())
	if out, err := c.CombinedOutput(); err == nil {
		t.Errorf("a new branch tracks %s, and its push would go there", out)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the clone's post-checkout hook ran")
	}

	// A folder already there is git's refusal, passed on, and left alone.
	there := filepath.Join(agents, "there")
	_ = os.MkdirAll(there, 0o700)
	_ = os.WriteFile(filepath.Join(there, "mine.txt"), []byte("mine\n"), 0o600)
	err := (Writer{}).WorktreeAdd(ctx, clone, there, "skein/there", workspace.Ref{Name: "origin/main"}, true)
	if err == nil || !strings.Contains(err.Error(), "git worktree add") {
		t.Errorf("a folder with files in it: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(there, "mine.txt")); string(b) != "mine\n" { //nolint:gosec // the test's own file
		t.Error("the folder's file was touched")
	}
}

// The command lines, as a test's Runner sees them: nothing that reads as
// an option reaches git, and a part missing is refused before it runs.
//
// What it costs when this fails: a branch named --force rewrites a worktree.
func TestTheCommandLineIsWorktreeAddAndNothingReadsAsAnOption(t *testing.T) {
	var got [][]string
	w := Writer{Run: func(_ context.Context, argv []string) ([]byte, error) { got = append(got, argv); return nil, nil }}
	ctx, base := context.Background(), workspace.Ref{Name: "origin/main", Commit: "3f2a9c1"}
	if err := w.WorktreeAdd(ctx, "/m", "/d", "b", base, true); err != nil {
		t.Fatal(err)
	}
	if err := w.WorktreeAdd(ctx, "/m", "/d", "b", base, false); err != nil {
		t.Fatal(err)
	}
	pre := "git -C /m worktree add "
	if len(got) != 2 || strings.Join(got[0], " ") != pre+"--no-track -b b /d origin/main" || strings.Join(got[1], " ") != pre+"/d b" {
		t.Errorf("ran %q", got)
	}
	for name, c := range map[string]struct {
		main, dir, branch string
		base              workspace.Ref
		create            bool
	}{
		"a branch":  {"/m", "/d", "--force", base, false},
		"a base":    {"/m", "/d", "b", workspace.Ref{Name: "-f"}, true},
		"no base":   {"/m", "/d", "b", workspace.Ref{}, true},
		"no branch": {"/m", "/d", "", base, false},
		"no clone":  {"", "/d", "b", base, false},
	} {
		if err := w.WorktreeAdd(ctx, c.main, c.dir, c.branch, c.base, c.create); err == nil {
			t.Errorf("%s was not refused", name)
		}
	}
	if len(got) != 2 {
		t.Errorf("a refused line reached the Runner: %q", got[2:])
	}
}

// A clone is made from its URL with no hook run; a folder already there is
// git's refusal, left as it was; an origin that cannot be read fails by
// name and prompts for nothing (R6). The command line is clone and its two
// parts, after --.
//
// What it costs when this fails: a person types a clone for every repo, a
// clone lands in a folder someone keeps files in, or a missing login hangs
// the apply at a prompt nobody sees.
func TestACloneIsMadeOnlyIntoAFolderThatIsNotThere(t *testing.T) {
	clone, at := cloned(t)
	origin := filepath.Join(filepath.Dir(clone), "origin.git")
	ctx, root := context.Background(), t.TempDir()
	made := filepath.Join(root, "repos", "me", "acme")
	if err := (Writer{}).Clone(ctx, origin, made); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, made, "rev-parse", "HEAD"); got != at {
		t.Errorf("the clone is at %s, want %s", got, at)
	}
	there := filepath.Join(root, "there")
	_ = os.MkdirAll(there, 0o700)
	_ = os.WriteFile(filepath.Join(there, "mine.txt"), []byte("mine\n"), 0o600)
	if err := (Writer{}).Clone(ctx, origin, there); err == nil || !strings.Contains(err.Error(), "git clone: ") {
		t.Errorf("a folder with files in it: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(there, "mine.txt")); string(b) != "mine\n" || exists(filepath.Join(there, ".git")) { //nolint:gosec // the test's own file
		t.Error("the folder was written into")
	}
	if err := (Writer{}).Clone(ctx, filepath.Join(root, "no-such.git"), filepath.Join(root, "x")); err == nil || !strings.Contains(err.Error(), "git clone: ") {
		t.Errorf("an origin that is not there: %v", err)
	}

	var got []string
	w := Writer{Run: func(_ context.Context, argv []string) ([]byte, error) { got = argv; return nil, nil }}
	if err := w.Clone(ctx, "https://github.com/me/acme", "/h/repos/me/acme"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "git clone --quiet -- https://github.com/me/acme /h/repos/me/acme" {
		t.Errorf("ran %q", got)
	}
	for _, c := range [][2]string{{"--upload-pack=x", "/d"}, {"https://github.com/me/acme", "-d"}, {"", "/d"}} {
		got = nil
		if err := w.Clone(ctx, c[0], c[1]); err == nil || got != nil {
			t.Errorf("%q was not refused before it ran", c)
		}
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// T-75, the write half (D26): an ignored file is copied from the
// main clone into a new worktree with its mode, and the worktree's git
// status stays clean; a file the folder has is left as it is, and a second
// copy copies nothing; a path out of the clone, or a link, is refused.
//
// What it costs when this fails: an agent's .env is overwritten, its tree
// reads as dirty and its stand-down is refused (R3), or a link copies a
// file from outside the repository.
func TestAnIgnoredFileIsCopiedOnceAndTheTreeStaysClean(t *testing.T) {
	clone, _ := cloned(t)
	_ = os.WriteFile(filepath.Join(clone, ".gitignore"), []byte(".env\n.npmrc\nlink\n"), 0o600)
	gitIn(t, clone, "add", ".gitignore")
	gitIn(t, clone, "commit", "-q", "-m", "ignore")
	_ = os.WriteFile(filepath.Join(clone, ".env"), []byte("A=1\n"), 0o640)
	_ = os.WriteFile(filepath.Join(clone, ".npmrc"), []byte("theirs\n"), 0o600)
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "agents", "b")
	if err := (Writer{}).WorktreeAdd(ctx, clone, dir, "skein/b", workspace.Ref{Name: "main"}, true); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, ".npmrc"), []byte("mine\n"), 0o600)
	got, err := (Writer{}).Include(ctx, clone, dir, []string{".env", ".npmrc"})
	if err != nil || strings.Join(got, " ") != ".env" {
		t.Fatalf("copied %q, %v", got, err)
	}
	trusttest.Perm(t, filepath.Join(dir, ".env"), 0o640)                          // the mode the source has
	if b, _ := os.ReadFile(filepath.Join(dir, ".npmrc")); string(b) != "mine\n" { //nolint:gosec // the test's own file
		t.Error("a file the folder had was overwritten")
	}
	if s := gitIn(t, dir, "status", "--porcelain"); s != "" {
		t.Errorf("the worktree is not clean after the copy: %s", s)
	}
	if got, err := (Writer{}).Include(ctx, clone, dir, []string{".env"}); err != nil || len(got) != 0 {
		t.Errorf("a second copy: %q %v", got, err)
	}
	outside := filepath.Join(isolate.TempDir(t), "hosts")
	if err := os.WriteFile(outside, []byte("theirs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testkit.Link(t, outside, filepath.Join(clone, "link"))
	for _, f := range []string{"../a.txt", outside, "link"} {
		if _, err := (Writer{}).Include(ctx, clone, dir, []string{f}); err == nil {
			t.Errorf("%s was copied", f)
		}
	}
}

// A made worktree and its main clone with .gitignore naming what a test
// plants, for the copy's two sides.
func includeFolders(t *testing.T) (clone, dir string) {
	t.Helper()
	clone, _ = cloned(t)
	_ = os.WriteFile(filepath.Join(clone, ".gitignore"), []byte("out/\nsecret/\n.env\n"), 0o600)
	gitIn(t, clone, "add", ".gitignore")
	gitIn(t, clone, "commit", "-q", "-m", "ignore")
	dir = filepath.Join(t.TempDir(), "agents", "b")
	// go-gitrun gives its version and config reads 10 s, which a hosted
	// runner has outrun. That stops the add before it writes, so it is tried
	// again, within a minute.
	add := func() error {
		return (Writer{}).WorktreeAdd(context.Background(), clone, dir, "skein/b", workspace.Ref{Name: "main"}, true)
	}
	err := add()
	for by := time.Now().Add(time.Minute); err != nil && strings.Contains(err.Error(), "before the deadline") && time.Now().Before(by); {
		err = add()
	}
	if err != nil {
		t.Fatal(err)
	}
	return clone, dir
}

// T-3439a, the target side: a link in the worktree that points out of it
// takes no file of the copy, and the refusal names the path and the side.
//
// What it costs when this fails: a link a repository's own files plant in
// a new worktree makes skein write a file outside the agent's folder.
func TestACopyThroughALinkInTheWorktreeIsRefusedAndWritesNothingOutside(t *testing.T) {
	clone, dir := includeFolders(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	_ = os.MkdirAll(filepath.Join(clone, "out"), 0o750)
	_ = os.WriteFile(filepath.Join(clone, "out", "x"), []byte("X=1\n"), 0o600)
	got, err := (Writer{}).Include(context.Background(), clone, dir, []string{"out/x"})
	if err == nil || len(got) != 0 {
		t.Fatalf("copied %q, %v", got, err)
	}
	if msg := err.Error(); !strings.Contains(msg, "out/x") || !strings.Contains(msg, "worktree") {
		t.Errorf("the refusal does not name the path and the side: %v", err)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Errorf("a file was written outside the worktree: %v", left)
	}
}

// T-3439b, the source side: a link among the ignored files, in a folder or
// as the file itself, that points out of the main clone is refused, and the
// worktree holds none of the outside file's bytes.
//
// What it costs when this fails: a repository's link hands a file from
// outside it, a key or a token, to the agent.
func TestACopyThroughALinkInTheMainCloneIsRefusedAndReadsNothingOutside(t *testing.T) {
	clone, dir := includeFolders(t)
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "key"), []byte("TOPSECRET\n"), 0o600)
	if err := os.Symlink(outside, filepath.Join(clone, "secret")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	_ = os.Symlink(filepath.Join(outside, "key"), filepath.Join(clone, ".env"))
	for _, f := range []string{"secret/key", ".env"} {
		got, err := (Writer{}).Include(context.Background(), clone, dir, []string{f})
		if err == nil || len(got) != 0 {
			t.Fatalf("%s: copied %q, %v", f, got, err)
		}
		if msg := err.Error(); !strings.Contains(msg, f) || !strings.Contains(msg, "main clone") {
			t.Errorf("%s: the refusal does not name the path and the side: %v", f, err)
		}
	}
	for _, f := range []string{"secret", ".env"} {
		if _, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s exists in the worktree after a refused copy", f)
		}
	}
}
