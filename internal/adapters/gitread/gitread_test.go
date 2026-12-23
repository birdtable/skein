package gitread

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The NUL-ended porcelain entries are the dirty paths, a space in a path
// kept, with no quoting to undo.
//
// What it costs when this fails: a refused stop names a path that is not
// the one with the unsaved work.
func TestThePorcelainEntriesAreTheDirtyPaths(t *testing.T) {
	t.Parallel()
	got := porcelainPaths([]byte(" M a.go\x00?? b dir/c.go\x00A  \"q\".go\x00"))
	if strings.Join(got, "|") != `a.go|b dir/c.go|"q".go` {
		t.Errorf("paths: %q", got)
	}
	if porcelainPaths(nil) != nil {
		t.Error("an empty answer has paths")
	}
}

// A real repository, read and left exactly as it was: not even the index
// is rewritten. Run under a git hook, as the pre-push hook runs make check,
// GIT_DIR names the pushing repository, so it is set here to a decoy that
// neither the test's git nor Read may touch.
//
// What it costs when this fails: under the pre-push hook, the test's git
// init reinitialises the clone it is pushed from, and Read reports that
// clone's state for every worktree.
func TestARealWorktreeIsReadAndLeftAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	decoy := filepath.Join(t.TempDir(), "decoy.git")
	t.Setenv("GIT_DIR", decoy)
	t.Setenv("GIT_WORK_TREE", decoy)
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // a test's own repository
		c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	run("init", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o600)
	run("add", "a.txt")
	run("commit", "-q", "-m", "a")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("b\n"), 0o600)
	index := filepath.Join(dir, ".git", "index")
	before, _ := os.Stat(index)
	s, err := Read(context.Background(), dir)
	// No upstream and no remote: its one commit is on no remote, so unpushed.
	if err != nil || s.Branch != "main" || s.Dirty == nil || *s.Dirty != 1 || s.Unpushed == nil || *s.Unpushed != 1 {
		t.Errorf("%+v %v", s, err)
	}
	if after, _ := os.Stat(index); !after.ModTime().Equal(before.ModTime()) {
		t.Error("reading the status rewrote the index")
	}
	if _, err := os.Stat(decoy); err == nil {
		t.Error("git wrote the repository GIT_DIR names")
	}
	if _, err := Read(context.Background(), filepath.Join(dir, "none")); err == nil {
		t.Error("a folder that is not there was read")
	}
	if _, err := Read(context.Background(), t.TempDir()); err == nil {
		t.Error("a folder outside any repository was read")
	}
}

// A worktree branch with no upstream, as setup's `git worktree add -b
// skein/<agent>` makes it, is unpushed by the commits no remote branch
// holds: none at first, one after a commit, none after a push without -u.
// It read as "not known" before, and R3 refused every stand-down of a hub
// that never pushed.
func TestABranchWithNoUpstreamCountsWhatNoRemoteHolds(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	clone, wt, run := pushedClone(t)
	run(clone, "worktree", "add", "-q", "-b", "skein/hub", wt)
	unpushed := func(want int) { t.Helper(); wantUnpushed(t, wt, want) }
	unpushed(0)
	run(wt, "commit", "-q", "--allow-empty", "-m", "work")
	unpushed(1)
	run(wt, "push", "-q", "origin", "skein/hub")
	unpushed(0)
	// A detached HEAD at a pushed commit, as an e2e agent leaves its
	// worktree after checking out what it tests, is pushed too.
	run(wt, "checkout", "-q", "--detach", "origin/main")
	unpushed(0)
}

// A branch whose upstream is the default branch, as `git worktree add -b
// <branch> <wt> origin/main` sets it, is pushed once any remote branch
// holds its commits: a push to origin/<branch> without -u leaves git
// counting it ahead of origin/main. The same holds once the upstream it
// tracked is gone. It read as unpushed before, and R3 refused the
// stand-down of an agent whose work was on the remote.
func TestABranchTrackingMainIsPushedWhenAnyRemoteBranchHoldsIt(t *testing.T) {
	t.Parallel()
	clone, wt, run := pushedClone(t)
	run(clone, "worktree", "add", "-q", "--track", "-b", "fix", wt, "origin/main")
	unpushed := func(want int) { t.Helper(); wantUnpushed(t, wt, want) }
	unpushed(0)
	run(wt, "commit", "-q", "--allow-empty", "-m", "work")
	unpushed(1)
	run(wt, "push", "-q", "origin", "fix")
	unpushed(0)
	run(wt, "commit", "-q", "--allow-empty", "-m", "more")
	unpushed(1)
	run(wt, "push", "-q", "origin", "fix")
	// The upstream it tracked is gone; origin/fix still holds the work.
	run(wt, "push", "-q", "origin", "fix:gone")
	run(wt, "fetch", "-q", "origin")
	run(wt, "branch", "-q", "--set-upstream-to", "origin/gone")
	run(clone, "push", "-q", "origin", ":gone")
	run(wt, "fetch", "-q", "--prune", "origin")
	unpushed(0)
}

// pushedClone is a bare remote with one commit on main, a clone of it, the
// path for a worktree of that clone, and a git run in a folder that fails
// the test.
func pushedClone(t *testing.T) (clone, wt string, run func(dir string, args ...string)) {
	t.Helper()
	root := isolate.TempDir(t)
	remote := filepath.Join(root, "remote.git")
	clone, wt = filepath.Join(root, "clone"), filepath.Join(root, "wt")
	run = func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // a test's own repository
		c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	run(root, "init", "-q", "--bare", "-b", "main", remote)
	run(root, "clone", "-q", remote, clone)
	run(clone, "commit", "-q", "--allow-empty", "-m", "init")
	run(clone, "push", "-q", "origin", "main")
	return clone, wt, run
}

// wantUnpushed fails the test unless Read counts want commits on wt that no
// remote holds, with no reason left.
func wantUnpushed(t *testing.T, wt string, want int) {
	t.Helper()
	s, err := Read(context.Background(), wt)
	if err != nil || s.Unpushed == nil || *s.Unpushed != want || s.Why != "" {
		got := "nil"
		if s.Unpushed != nil {
			got = strconv.Itoa(*s.Unpushed)
		}
		t.Errorf("want %d unpushed, got %s (why %q): %v", want, got, s.Why, err)
	}
}

// slowGit puts a git first on PATH that never answers the first slow calls,
// sleeping until the limit kills it, then answers a clean branch, and counts
// its calls in dir.
func slowGit(t *testing.T, slow int) string {
	t.Helper()
	bin := t.TempDir()
	// A fetch's check of the clone's config (#237, through gitrun: its git
	// version, then a config with only the local row every clone has) and
	// its read of the default branch's name (#408) are not tries of the fetch.
	steps := []fake.Step{fake.When("* --global *", fake.Exit(1))}
	steps = append(steps, onArg("version", fake.Out("git version 2.56.0\n"))...)
	steps = append(steps, onArg("config", fake.Out("local\x00core.repositoryformatversion\n0\x00"))...)
	steps = append(steps, onArg("for-each-ref", fake.Exit(0))...)
	steps = append(steps, onArg("rev-parse", fake.Exit(1))...)
	// Each try adds its number to the calls file, and the first slow of
	// them never answer. No test here makes a third.
	answer := fake.Out("## main...origin/main\n")
	try := func(n int) []fake.Step {
		then := []fake.Step{
			fake.WriteFile(filepath.Join(bin, "try"+strconv.Itoa(n)), ""),
			fake.WriteFile(filepath.Join(bin, "calls"), strconv.Itoa(n)+"\n"),
		}
		if n <= slow {
			return append(then, fake.Sleep(600*time.Second))
		}
		return append(then, answer)
	}
	steps = append(steps, fake.IfExists(filepath.Join(bin, "try1"),
		[]fake.Step{fake.IfExists(filepath.Join(bin, "try2"), []fake.Step{answer}, try(2))},
		try(1)))
	fake.Program(t, bin, "git", steps...)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

// onArg is the steps a stand-in git does when one of its arguments is arg.
func onArg(arg string, then ...fake.Step) []fake.Step {
	return []fake.Step{
		fake.When(arg, then...), fake.When(arg+" *", then...),
		fake.When("* "+arg, then...), fake.When("* "+arg+" *", then...),
	}
}

// A git status that runs past its limit is tried once more before
// the worktree is unread, and when it is, the reason says it was slow, not
// an empty "git status: "; a deadline the caller set is not tried again.
// gitrun ends a run past its deadline (ErrDeadline); a stub stands in for
// the slow read, so the test waits no real seconds.
//
// What it costs when this fails: on a loaded machine R3 refuses every stop
// and idle sleep over a tree it only could not read in time, and says
// nothing of why.
func TestASlowStatusIsTriedAgainAndSaysItWasSlow(t *testing.T) {
	old := statusOnce
	t.Cleanup(func() { statusOnce = old })
	dir := t.TempDir()
	slow := func(n int) *int {
		calls := 0
		statusOnce = func(ctx context.Context, _ string, _ time.Duration) (State, error) {
			calls++
			if calls <= n {
				return State{}, gitrun.ErrDeadline
			}
			if err := ctx.Err(); err != nil {
				return State{}, err
			}
			zero := 0
			return State{Branch: "main", Dirty: &zero, Unpushed: &zero}, nil
		}
		return &calls
	}

	slow(1)
	st, err := Read(context.Background(), dir)
	if err != nil || st.Branch != "main" || st.Dirty == nil || *st.Dirty != 0 {
		t.Fatalf("one slow answer, then a clean tree: %+v %v", st, err)
	}

	slow(2)
	if _, err := Read(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "slow to read") {
		t.Errorf("two slow answers: %v", err)
	}

	calls := slow(2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = Read(ctx, dir); err == nil || !strings.Contains(err.Error(), "canceled") || strings.Contains(err.Error(), "slow") || *calls > 1 {
		t.Errorf("the caller's deadline: %v, %d calls", err, *calls)
	}

	// gitrun takes no deadline past 10 seconds: a longer limit is read as 10.
	t.Cleanup(func() { SetStatusTimeout(0) })
	SetStatusTimeout(time.Minute)
	var got time.Duration
	statusOnce = func(_ context.Context, _ string, limit time.Duration) (State, error) {
		got = limit
		return State{}, gitrun.ErrPastCap
	}
	_, _ = Read(context.Background(), dir)
	if got != MaxStatusTimeout {
		t.Errorf("a minute's limit was read as %s", got)
	}
}

// A linked worktree moves with its branch and its work, and a folder that
// is not a worktree is an error.
//
// What it costs when this fails: skein agent rename leaves an agent's worktree
// under the name it gave up, or loses what was in it.
func TestAWorktreeMovesWithItsBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "decoy.git"))
	root, err := filepath.EvalSymlinks(t.TempDir()) // git lists a worktree by its real path: /var is /private/var on a Mac
	if err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(root, "clone")
	from, to := filepath.Join(root, "builder-2"), filepath.Join(root, "fixer-1")
	run := func(args ...string) string {
		c := exec.Command("git", append([]string{"-C", clone}, args...)...) //nolint:noctx // a test's own repository
		c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	if err := os.MkdirAll(clone, 0o700); err != nil {
		t.Fatal(err)
	}
	run("init", "-q", "-b", "main")
	_ = os.WriteFile(filepath.Join(clone, "a.txt"), []byte("a\n"), 0o600)
	run("add", "a.txt")
	run("commit", "-q", "-m", "a")
	run("worktree", "add", "-q", "-b", "skein/builder-2", from)
	_ = os.WriteFile(filepath.Join(from, "b.txt"), []byte("b\n"), 0o600)

	if err := WorktreeMove(context.Background(), from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(from); err == nil {
		t.Error("the old folder is still there")
	}
	if b, err := os.ReadFile(filepath.Join(to, "b.txt")); err != nil || string(b) != "b\n" {
		t.Errorf("the work did not move: %q %v", b, err)
	}
	if list := run("worktree", "list", "--porcelain"); !strings.Contains(list, filepath.ToSlash(to)) || !strings.Contains(list, "refs/heads/skein/builder-2") {
		t.Errorf("git does not list the worktree at its new place on its old branch:\n%s", list)
	}
	if err := WorktreeMove(context.Background(), filepath.Join(root, "none"), filepath.Join(root, "other")); err == nil {
		t.Error("a folder that is no worktree was moved")
	}
}

// spec.Git reads a worktree through gitread. A real tree is
// read with its counts, and one with a commit is not clean; a tree that
// can't be read is an error with no count, so it is unread, never clean
// (R3, R5).
//
// What it costs when this fails: a caller that names only spec stops an
// agent whose tree it never read, as though it were clean.
func TestTheGitSlotReadsAWorktreeAndAnUnreadOneIsNotClean(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	var g spec.Git = DefaultBranch{}
	dir := t.TempDir()
	c := exec.Command("git", "-C", dir, "init", "-q", "-b", "main") //nolint:noctx // a test's own repository
	c.Env = testkit.Clean(os.Environ())
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o600)
	w, err := g.Status(context.Background(), dir)
	if err != nil || w.Branch != "main" || w.Dirty == nil || *w.Dirty != 1 || len(w.Paths) != 1 || w.Paths[0] != "a.txt" || w.Clean() != spec.No {
		t.Errorf("a tree with a new file: %+v %v, clean %d", w, err, w.Clean())
	}
	for _, d := range []string{filepath.Join(dir, "none"), t.TempDir()} {
		w, err := g.Status(context.Background(), d)
		if err == nil || w.Dirty != nil || w.Unpushed != nil || w.Clean() != spec.Unread {
			t.Errorf("%s, which can't be read: %+v %v, clean %d, want an error and unread", d, w, err, w.Clean())
		}
	}
}

// A short read past its own limit, such as the rev-parse that finds a
// roster's clone, is tried once more before it is unread, and a deadline the
// caller set is not tried again. The limit is fired by hand when the fake git
// has started, so the test waits no real seconds.
//
// What it costs when this fails: on a loaded machine one slow start of git
// makes check, status and doctor say the roster's lag was not read, and check
// warns over a roster that is fine.
func TestASlowShortReadIsTriedAgain(t *testing.T) { //nolint:paralleltest // serial: slowGit sets PATH with t.Setenv, and the limit's timer is swapped
	dir := isolate.TempDir(t)
	count := func(bin string) string {
		b, _ := os.ReadFile(filepath.Join(bin, "calls"))
		return strings.TrimSpace(string(b))
	}

	bin := slowGit(t, 1)
	pastTheFetchLimit(t, bin, 1)
	if _, err := read(context.Background(), ShortTimeout(), dir, "rev-list", "--count", "HEAD"); err != nil {
		t.Fatalf("one slow read, then an answer: %v", err)
	}
	if n := count(bin); n != "2" {
		t.Errorf("the read ran %s times, want 2", n)
	}

	bin = slowGit(t, 2)
	pastTheFetchLimit(t, bin, 2)
	if _, err := read(context.Background(), ShortTimeout(), dir, "rev-list", "--count", "HEAD"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("two slow reads: %v", err)
	}
	if n := count(bin); n != "2" {
		t.Errorf("two slow reads ran %s times, want 2", n)
	}

	bin = slowGit(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := read(ctx, ShortTimeout(), dir, "rev-list", "--count", "HEAD"); err == nil || count(bin) == "2" {
		t.Errorf("the caller's deadline: %v, tried again (%s calls)", err, count(bin))
	}
}
