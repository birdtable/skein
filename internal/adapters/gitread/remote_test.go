package gitread

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// gitIn runs git in dir for a test's own repositories.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // a test's own repository
	c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	// a commit's time the test sets is its own, which testkit.Clean leaves out with every GIT_
	if at, ok := os.LookupEnv("GIT_COMMITTER_DATE"); ok {
		c.Env = append(c.Env, "GIT_COMMITTER_DATE="+at)
	}
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// The main clone's default branch is read as the remote has it, after a
// fetch, and what a push would carry is the paths since the upstream.
//
// What it costs when this fails: the brief reads a run log from a stale or
// local branch, and the docs-only gate lets a code push through.
func TestTheRemoteDefaultBranchIsReadAndAPushsPathsAreListed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.MkdirAll(filepath.Join(seed, "docs", "runs"), 0o700)
	_ = os.WriteFile(filepath.Join(seed, "docs", "runs", "2026-10-21.md"), []byte("NOW (builder-2): ticket #41\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, root, "clone", "-q", origin, clone)

	_ = os.WriteFile(filepath.Join(seed, "phase.json"), []byte(`{"phase":"paused"}`), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "b")
	gitIn(t, seed, "push", "-q", "origin", "main")
	ctx := context.Background()
	if _, err := Show(ctx, clone, DefaultRef, "phase.json"); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "path 'phase.json' does not exist in 'origin/HEAD'") {
		t.Errorf("a file pushed after the clone, read before any fetch, is no file there yet, said as git says it: %v", err)
	}
	if _, err := Show(ctx, filepath.Join(root, "never-cloned"), DefaultRef, "package.json"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a clone that is not there reads as a clone that lacks the file, so unread reads as clean (R5): %v", err)
	}
	if err := Fetch(ctx, clone); err != nil {
		t.Fatal(err)
	}
	b, err := Show(ctx, clone, DefaultRef, "phase.json")
	if err != nil || string(b) != `{"phase":"paused"}` {
		t.Errorf("phase.json after a fetch: %q %v", b, err)
	}
	files, err := Files(ctx, clone, DefaultRef, "docs/runs")
	if err != nil || !slices.Equal(files, []string{"docs/runs/2026-10-21.md"}) {
		t.Errorf("run logs: %v %v", files, err)
	}
	if _, err := Show(ctx, clone, "--output=x", "a"); err == nil {
		t.Error("a ref that is a flag was passed to git")
	}
	if _, err := Files(ctx, clone, DefaultRef, "../x"); err == nil {
		t.Error("a folder outside the repo was listed")
	}

	_ = os.WriteFile(filepath.Join(seed, "docs", "a.md"), []byte("a"), 0o600)
	_ = os.WriteFile(filepath.Join(seed, "main.go"), []byte("package main"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "c")
	out, err := Outgoing(ctx, seed)
	if err != nil || !slices.Equal(out, []string{"docs/a.md", "main.go"}) {
		t.Errorf("outgoing: %v %v", out, err)
	}
	gitIn(t, clone, "checkout", "-q", "-b", "new")
	_ = os.WriteFile(filepath.Join(clone, "b.go"), []byte("package b"), 0o600)
	gitIn(t, clone, "add", ".")
	gitIn(t, clone, "commit", "-q", "-m", "d")
	if out, err := Outgoing(ctx, clone); err != nil || !slices.Equal(out, []string{"b.go"}) {
		t.Errorf("a branch with no upstream is read against the default branch: %v %v", out, err)
	}
	if _, err := Remote(ctx, seed); err == nil {
		t.Error("a local path as origin was read as owner/name")
	}
	if _, err := Outgoing(ctx, t.TempDir()); err == nil {
		t.Error("a folder outside any repository was read")
	}
}

// A remote URL in each form git takes names its owner and repo.
func TestARemoteURLNamesItsRepo(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/acme/shop.git": "acme/shop",
		"git@github.com:acme/shop.git":     "acme/shop",
		"ssh://git@example.com/acme/shop":  "acme/shop",
		"https://example.com/acme/shop/":   "acme/shop",
	} {
		if got, err := RepoOf(url); err != nil || got != want {
			t.Errorf("%s: %q %v", url, got, err)
		}
	}
	for _, bad := range []string{"", "shop", "https://example.com", "/tmp/x"} {
		if got, err := RepoOf(bad); err == nil {
			t.Errorf("%q read as %q", bad, got)
		}
	}
}

// A git past its timeout is told to stop, not killed, so it takes its lock
// files away: a fetch killed outright left a ref's .lock in the live
// trial's clone. The stand-in git traps SIGTERM and says so; it
// fails against the kill that exec.CommandContext sends by default. Where
// a system sends a process nothing it can catch, go-proc holds no grace and
// the git is ended at once, which is what is held there.
func TestAGitPastItsTimeoutIsToldToStop(t *testing.T) {
	bin, mark := t.TempDir(), filepath.Join(t.TempDir(), "term")
	steps := []fake.Step{fake.When("warm", fake.Exit(0))}
	steps = append(steps, onArg("version", fake.Out("git version 2.56.0\n"))...)
	steps = append(steps, onArg("config", fake.Out("local\x00core.repositoryformatversion\n0\x00"))...)
	steps = append(steps, fake.Custom("trap", mark), fake.Sleep(600*time.Second))
	git := fake.From(gitFake).Program(t, bin, "git", steps...)
	// A new program's first start can take macOS a second to check: run it
	// once, so the timeout below falls while the stand-in runs.
	if err := exec.Command(git, "warm").Run(); err != nil { //nolint:noctx,gosec // a test's own stand-in
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	v := gitrun.Verb{Name: "fetch", Args: words("fetch", "--quiet", "origin"), Max: maxRead, Writes: true, Deadline: MaxStatusTimeout}
	if _, err := writeVerb(context.Background(), 300*time.Millisecond, t.TempDir(), v, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a git past its timeout: %v", err)
	}
	if _, err := proc.Holds(proc.Cmd{Path: git, Timeout: time.Second, MaxOutput: 1, Grace: time.Second}); errors.Is(err, proc.ErrNoGrace) {
		return
	}
	if b, err := os.ReadFile(mark); err != nil || strings.TrimSpace(string(b)) != "term" { //nolint:gosec // the test's own file
		t.Errorf("git was not told to stop (SIGTERM) at its timeout: %v", err)
	}
}

// pastTheFetchLimit fires git()'s limit once for each of n slow calls,
// when the fake git in bin has counted that call and a limit is waiting,
// so a test waits no real seconds. Firing sooner ends a call before git
// runs, and the next one takes its place as the slow one.
func pastTheFetchLimit(t *testing.T, bin string, n int) {
	t.Helper()
	var mu sync.Mutex
	var waiting []chan time.Time
	old := gitAfter
	gitAfter = func(time.Duration) <-chan time.Time {
		c := make(chan time.Time, 1)
		mu.Lock()
		waiting = append(waiting, c)
		mu.Unlock()
		return c
	}
	stop, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(stop); <-done; gitAfter = old })
	go func() {
		defer close(done)
		for k := 1; k <= n; k++ {
			for {
				b, _ := os.ReadFile(filepath.Join(bin, "calls"))
				c, _ := strconv.Atoi(strings.TrimSpace(string(b)))
				mu.Lock()
				ready := c >= k && len(waiting) > 0
				mu.Unlock()
				if ready {
					break
				}
				select {
				case <-stop:
					return
				case <-time.After(time.Millisecond):
				}
			}
			mu.Lock()
			for _, w := range waiting {
				w <- time.Time{}
			}
			waiting = nil
			mu.Unlock()
		}
	}()
}

// A fetch that runs past its limit is tried once more before the
// phase is unread, and a deadline the caller set is not tried again.
//
// What it costs when this fails: at a load of 20 to 40 the 2 second fetch
// times out, the phase has no fresh cache, and the push and ask guards deny
// everything until one fetch gets through.
func TestASlowFetchIsTriedAgain(t *testing.T) {
	t.Cleanup(func() { SetFetchTimeout(0) })
	dir := t.TempDir()

	// The first fetch never answers, so the limit alone ends it; the second
	// has the whole limit, wide enough for a fork under load (see #116).
	// The limit waits on a Fake clock the test moves past it, so no real seconds pass.
	SetFetchTimeout(5 * time.Second)
	bin := slowGit(t, 1)
	pastTheFetchLimit(t, bin, 1)
	if err := Fetch(context.Background(), dir); err != nil {
		t.Fatalf("one slow fetch, then an answer: %v", err)
	}
	if calls, _ := os.ReadFile(filepath.Join(bin, "calls")); strings.TrimSpace(string(calls)) != "2" { //nolint:errcheck // an empty count fails below
		t.Errorf("fetch tried %s times, want 2", calls)
	}

	SetFetchTimeout(time.Second)
	pastTheFetchLimit(t, slowGit(t, 2), 2)
	if err := Fetch(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("two slow fetches: %v", err)
	}

	bin = slowGit(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := Fetch(ctx, dir)
	calls, _ := os.ReadFile(filepath.Join(bin, "calls"))                                                                       //nolint:errcheck // an empty count is 0
	if n, _ := strconv.Atoi(strings.TrimSpace(string(calls))); err == nil || strings.Contains(err.Error(), "twice") || n > 1 { //nolint:errcheck // an empty count is 0
		t.Errorf("the caller's deadline: %v, %s calls", err, calls)
	}
}

// The fetch limit is machine.toml's [git] fetch_timeout, 15s unset.
// The status limit is its [git] status_timeout, and its default is
// gitread's.
func TestTheStatusAndFetchLimitsAreSetAndDefault(t *testing.T) {
	t.Cleanup(func() { SetFetchTimeout(0) })
	if got := StatusTimeout(); got != DefaultStatusTimeout || DefaultStatusTimeout < 10*time.Second {
		t.Errorf("the status default: %s", got)
	}
	if FetchTimeout() != 15*time.Second {
		t.Errorf("default %s", FetchTimeout())
	}
	SetFetchTimeout(30 * time.Second)
	if FetchTimeout() != 30*time.Second {
		t.Errorf("set %s", FetchTimeout())
	}
}

// A stale lock on a branch other than the default no longer fails the
// fetch the phase read makes.
//
// What it costs when this fails: one lock left on any ref makes every fetch
// fail, the phase unreadable, and every push and question denied (#408).
func TestAStaleLockOnAnotherRefDoesNotStopTheDefaultBranchFetch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "a"), []byte("a"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, seed, "push", "-q", "origin", "main:other")
	gitIn(t, root, "clone", "-q", origin, clone)

	_ = os.WriteFile(filepath.Join(seed, "phase.json"), []byte(`{"phase":"paused"}`), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "b")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, seed, "push", "-q", "origin", "main:other")
	lock := filepath.Join(clone, ".git", "refs", "remotes", "origin", "other.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := Fetch(ctx, clone); err != nil {
		t.Fatalf("a stale lock on origin/other stopped the fetch: %v", err)
	}
	b, err := Show(ctx, clone, DefaultRef, "phase.json")
	if err != nil || string(b) != `{"phase":"paused"}` {
		t.Errorf("phase.json after the fetch: %q %v", b, err)
	}
}

// A ref's commit is read only for that ref, never one below it, and the
// default branch is the one origin/HEAD names.
//
// What it costs when this fails: skein checks out skein/builder-2's
// commits for skein/builder-2/fix, or starts a new branch from nowhere.
func TestARefAndTheDefaultBranchAreReadExactly(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "a.txt"), []byte("a\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, root, "clone", "-q", origin, clone)
	gitIn(t, clone, "branch", "skein/b/fix")
	ctx := context.Background()

	if at, err := RefAt(ctx, clone, "refs/heads/skein/b"); err != nil || at != "" {
		t.Errorf("a ref below the one asked answered for it: %q %v", at, err)
	}
	main, err := RefAt(ctx, clone, "refs/heads/main")
	if err != nil || len(main) != 40 {
		t.Fatalf("main: %q %v", main, err)
	}
	if at, _ := RefAt(ctx, clone, "refs/heads/skein/b/fix"); at != main {
		t.Errorf("skein/b/fix is at %q, want %s", at, main)
	}
	if _, err := RefAt(ctx, clone, "main"); err == nil {
		t.Error("a short name was read as a ref")
	}
	if local, remote, err := Branch(ctx, clone, "skein/b/fix"); err != nil || local != main || remote != "" {
		t.Errorf("branch: %q %q %v", local, remote, err)
	}
	if local, remote, err := Branch(ctx, clone, "main"); err != nil || local != main || remote != main {
		t.Errorf("main, here and on origin: %q %q %v", local, remote, err)
	}
	name, at, err := Default(ctx, clone)
	if err != nil || name != "origin/main" || at != main {
		t.Errorf("default: %q %q %v, want origin/main %s", name, at, err, main)
	}
	if name, at, err := Default(ctx, seed); err != nil || name != "" || at != "" {
		t.Errorf("a repository with no origin/HEAD: %q %q %v", name, at, err)
	}
}

// What is at a folder is read from its .git, running no git: a worktree of
// the main clone, one of another clone, a clone, a folder, a file, nothing;
// and the clone's worktree list names each one's branch.
//
// What it costs when this fails: skein starts an agent in another
// repository's worktree, or adds a second worktree on a branch already out.
func TestAFolderIsReadAsTheMainClonesWorktreeOrNot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	origin, seed, main, other := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "main"), filepath.Join(root, "other")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, root, "clone", "-q", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "a.txt"), []byte("a\n"), 0o600)
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-q", "-m", "a")
	gitIn(t, seed, "push", "-q", "origin", "main")
	gitIn(t, root, "clone", "-q", origin, main)
	gitIn(t, root, "clone", "-q", origin, other)
	mine, theirs := filepath.Join(root, "agents", "b"), filepath.Join(root, "agents", "x")
	gitIn(t, main, "worktree", "add", "-q", "-b", "skein/b", mine)
	gitIn(t, other, "worktree", "add", "-q", "-b", "skein/x", theirs)
	folder, file := filepath.Join(root, "agents", "f"), filepath.Join(root, "agents", "file")
	_ = os.MkdirAll(folder, 0o700)
	_ = os.WriteFile(file, nil, 0o600)
	for dir, want := range map[string]Found{mine: WorktreeOfMain, theirs: WorktreeElse, other: Clone, folder: Folder, file: File,
		filepath.Join(root, "agents", "none"): Missing} {
		if got, err := Look(main, dir); err != nil || got != want {
			t.Errorf("%s: %v %v, want %v", dir, got, err, want)
		}
	}
	wts, err := Worktrees(context.Background(), main)
	if err != nil || len(wts) != 2 || wts[0].Branch != "main" || wts[1].Branch != "skein/b" {
		t.Errorf("worktrees: %+v %v", wts, err)
	}
	if r, _ := filepath.EvalSymlinks(mine); len(wts) == 2 && wts[1].Dir != r && wts[1].Dir != mine {
		t.Errorf("the worktree's folder is %s, want %s", wts[1].Dir, mine)
	}
}

// T-75, the read half (D26): the files .worktreeinclude names are
// read as Claude reads them, only those that match and are gitignored: a
// tracked file it names is not one, and an ignored file it does not name
// is not one. A clone with no .worktreeinclude names none.
//
// What it costs when this fails: a new worktree lacks the .env its agent
// needs, or skein copies a tracked file over the branch's own.
func TestTheIncludedFilesAreTheIgnoredOnesTheIncludeFileNames(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	clone := t.TempDir()
	gitIn(t, clone, "init", "-q", "-b", "main")
	ctx := context.Background()
	if got, err := Included(ctx, clone); err != nil || got != nil {
		t.Fatalf("no include file: %q %v", got, err)
	}
	for name, body := range map[string]string{
		".gitignore":       ".env\napps/*/.env\nbuild/\n",
		IncludeFile:        ".env\napps/*/.env\nconfig.json\n",
		"config.json":      "{}\n",
		".env":             "A=1\n",
		"apps/web/.env":    "B=2\n",
		"build/out.js":     "x\n",
		"apps/web/main.go": "package main\n",
	} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(clone, name)), 0o700)
		_ = os.WriteFile(filepath.Join(clone, name), []byte(body), 0o600)
	}
	gitIn(t, clone, "add", ".gitignore", IncludeFile, "config.json", "apps/web/main.go")
	gitIn(t, clone, "commit", "-q", "-m", "a")
	got, err := Included(ctx, clone)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{".env", "apps/web/.env"}) {
		t.Errorf("included %q, %v", got, err)
	}
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("mine\n"), 0o600)
	if a := Absent(dir, got); !slices.Equal(a, []string{"apps/web/.env"}) {
		t.Errorf("absent %q", a)
	}
}

// A run log's lines are read with the time each was committed, and its
// blob's id changes only with its bytes (#276): the index takes a NOW
// line's time from the commit that wrote it, so a rebuild finds the same.
//
// What it costs when this fails: every NOW line is at the time the index
// read it, or a run log is read again on every answer.
func TestBlameIsEachLinesCommitTimeAndBlobsChangeWithTheBytes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	_ = os.MkdirAll(filepath.Join(dir, "docs", "runs"), 0o700)
	log := filepath.Join(dir, "docs", "runs", "2026-10-21.md")
	commit := func(text, at string) {
		t.Helper()
		t.Setenv("GIT_COMMITTER_DATE", at)
		_ = os.WriteFile(log, []byte(text), 0o600)
		gitIn(t, dir, "add", ".")
		gitIn(t, dir, "commit", "-q", "-m", at)
	}
	commit("# Run log\nNOW (hub): #12\n", "2026-10-21T09:00:00Z")
	ctx := context.Background()
	first, err := Blobs(ctx, dir, "HEAD", "docs/runs")
	if err != nil || len(first) != 1 || first["docs/runs/2026-10-21.md"] == "" {
		t.Fatalf("blobs: %v %v", first, err)
	}
	commit("# Run log\nNOW (hub): #12, then #14\nNOW (builder-2): #13\n", "2026-10-21T11:30:00Z")
	bl, err := Blame(ctx, dir, "HEAD", "docs/runs/2026-10-21.md")
	nine, half := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC), time.Date(2026, 10, 21, 11, 30, 0, 0, time.UTC)
	want := []spec.Blamed{{Text: "# Run log", At: nine}, {Text: "NOW (hub): #12, then #14", At: half}, {Text: "NOW (builder-2): #13", At: half}}
	if err != nil || !slices.Equal(bl, want) {
		t.Errorf("blame:\n got %v %v\nwant %v", bl, err, want)
	}
	if again, err := Blobs(ctx, dir, "HEAD", "docs/runs"); err != nil || again["docs/runs/2026-10-21.md"] == first["docs/runs/2026-10-21.md"] {
		t.Errorf("the blob of a changed file: %v %v", again, err)
	}
	if _, err := Blame(ctx, dir, "--output=x", "a"); err == nil {
		t.Error("a ref that is a flag was passed to git")
	}
}
