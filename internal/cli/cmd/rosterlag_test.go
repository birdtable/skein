package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/filestest"
	"github.com/birdtable/go-testkit"
	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/plan"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// quietGit is the argv of a git run in dir with git's background maintenance
// off: a run it starts after a commit, a push or a clone can drop
// maintenance.lock into the tree while the pair is copied.
func quietGit(dir string, args ...string) []string {
	return append([]string{"-c", "maintenance.auto=false", "-c", "gc.auto=0", "-C", dir}, args...)
}

// gitAs runs git in dir as a test's own committer.
func gitAs(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", quietGit(dir, args...)...) //nolint:noctx,gosec // a test's own repository
	c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// lagPair is the test process's one roster pair: a bare origin whose main
// gained a commit to skein.toml after the clone was made. Ten git processes
// a test made it, and a test makes it eight times.
var lagPair struct {
	once          sync.Once
	origin, clone string
	err           error
}

func makeLagPair() {
	dir, err := os.MkdirTemp("", "skein-stale")
	if err != nil {
		lagPair.err = err
		return
	}
	lagPair.origin, lagPair.clone = filepath.Join(dir, "fleet.git"), filepath.Join(dir, "fleet")
	seed := filepath.Join(dir, "seed")
	run := func(d string, args ...string) bool {
		c := exec.Command("git", quietGit(d, args...)...) //nolint:noctx,gosec // a test's own repository
		c.Env = append(testkit.Clean(os.Environ()), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
		if out, err := c.CombinedOutput(); err != nil {
			lagPair.err = fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
			return false
		}
		return true
	}
	write := func(body string) bool {
		if err := os.WriteFile(filepath.Join(seed, "skein.toml"), []byte(body), 0o600); err != nil {
			lagPair.err = err
			return false
		}
		return true
	}
	off := func(d string) bool {
		// longpaths: a test's folder is named for the test, and git on Windows stops at 260 letters without it
		return run(d, "config", "maintenance.auto", "false") && run(d, "config", "gc.auto", "0") && run(d, "config", "core.longpaths", "true")
	}
	_ = run(dir, "init", "-q", "--bare", "-b", "main", lagPair.origin) && off(lagPair.origin) &&
		run(dir, "clone", "-q", lagPair.origin, seed) && off(seed) &&
		write("cap = 1\n") &&
		run(seed, "add", ".") &&
		run(seed, "commit", "-q", "-m", "a roster") &&
		run(seed, "push", "-q", "origin", "main") &&
		run(dir, "clone", "-q", lagPair.origin, lagPair.clone) && off(lagPair.clone) &&
		write("cap = 2\nidle_notice_after = \"15m\"\n") &&
		run(seed, "commit", "-q", "-am", "the cap is 2") &&
		run(seed, "push", "-q", "origin", "main")
}

// staleRoster is a roster clone whose origin's main gained a commit to
// skein.toml after the clone was made: a copy of the process's one pair,
// the clone's origin pointed at the copy's.
func staleRoster(t *testing.T) (roster, clone string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	lagPair.once.Do(makeLagPair)
	if lagPair.err != nil {
		t.Fatal(lagPair.err)
	}
	root := t.TempDir()
	origin := filepath.Join(root, "fleet.git")
	clone = filepath.Join(root, "fleet")
	for from, to := range map[string]string{lagPair.origin: origin, lagPair.clone: clone} {
		if err := os.Mkdir(to, 0o700); err != nil {
			t.Fatal(err)
		}
		filestest.CopyTree(t, to, from)
	}
	config := filepath.Join(clone, ".git", "config")
	b, err := os.ReadFile(config)
	inConfig := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) } // git escapes a \ in its config
	if err != nil || !strings.Contains(string(b), inConfig(lagPair.origin)) {
		t.Fatalf("the clone's config names no remote %s: %v\n%s", lagPair.origin, err, b)
	}
	if err := os.WriteFile(config, []byte(strings.ReplaceAll(string(b), inConfig(lagPair.origin), inConfig(origin))), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(clone, "skein.toml"), clone
}

// The pair's three repositories keep git's background maintenance off in their
// own config, read from the files, since a -c switch would hide a missing key, and
// the copy a test gets holds them too.
//
// What it costs when this fails: git's maintenance drops maintenance.lock into
// a repository while the pair is copied, and a race run fails on a fixture
// that is not the code's.
func TestTheLagPairHoldsNoAutoMaintenance(t *testing.T) {
	t.Parallel()
	_, clone := staleRoster(t)
	for _, cfg := range []string{filepath.Join(filepath.Dir(clone), "fleet.git", "config"), filepath.Join(clone, ".git", "config")} {
		b, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"[maintenance]\n\tauto = false\n", "[gc]\n\tauto = 0\n"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s holds no %q:\n%s", cfg, want, b)
			}
		}
	}
}

// A roster whose clone is behind its origin is named, with how far,
// what keeps it there and the commits it lacks, and is left as it is: the
// watch fetches the clone first, a command that only reads compares with
// the last fetch, and none moves the checkout, dirty, diverged, detached
// or clean. A diverged clone is said to have diverged. A roster in step, in
// no clone, or in one whose origin sets no default branch says nothing; a
// reading that fails is unread, never in step (#661's review).
//
// What it costs when this fails: a roster clone sits a day behind what
// people pushed, four roster commits never take effect, and nothing says
// so.
func TestARosterBehindItsOriginIsNamedAndLeftAsItIs(t *testing.T) {
	roster, clone := staleRoster(t)
	ctx := context.Background()
	if line, unread := rosterBehind(ctx, envDirs(t), nil, roster, false); line != "" || unread != "" {
		t.Errorf("before any fetch it reads as in step, and said %q %q", line, unread)
	}
	head := gitAs(t, clone, "rev-parse", "HEAD")
	line, unread := rosterBehind(ctx, envDirs(t), nil, roster, true)
	for _, want := range []string{"roster is 1 commit behind origin/main, not applied: its checkout is clean, and the watch fast-forwards it at its next round, or git -C ", " merge --ff-only --no-overwrite-ignore origin/main applies them now", "the cap is 2"} {
		if !strings.Contains(line, want) || unread != "" {
			t.Errorf("a clean clone behind: %q %q, want %q", line, unread, want)
		}
	}
	if again, _ := rosterBehind(ctx, envDirs(t), nil, roster, false); again != line {
		t.Errorf("a read with no fetch says %q, after the watch's %q", again, line)
	}

	_ = os.WriteFile(roster, []byte("cap = 3\n"), 0o600)
	// an edit moves no git file, so a reading this process kept once the clone
	// was 2 s old stands (KeptLag): the index moves, as for a new command
	now := time.Now()
	if err := os.Chtimes(filepath.Join(clone, ".git", "index"), now, now); err != nil {
		t.Fatal(err)
	}
	if line, _ := rosterBehind(ctx, envDirs(t), nil, roster, true); !strings.Contains(line, "roster is 1 commit behind origin/main, not applied: skein.toml is changed and not committed") {
		t.Errorf("a dirty clone: %q", line)
	}
	if b, _ := os.ReadFile(roster); string(b) != "cap = 3\n" { //nolint:gosec // the test's own roster
		t.Errorf("the dirty roster was changed: %q", b)
	}
	gitAs(t, clone, "checkout", "-q", "--", "skein.toml")

	gitAs(t, clone, "checkout", "-q", "--detach")
	if line, _ := rosterBehind(ctx, envDirs(t), nil, roster, false); !strings.Contains(line, "not applied: its HEAD is detached") {
		t.Errorf("a detached HEAD: %q", line)
	}
	gitAs(t, clone, "checkout", "-q", "main")

	_ = os.WriteFile(filepath.Join(clone, "notes.md"), []byte("mine"), 0o600)
	gitAs(t, clone, "add", "notes.md")
	gitAs(t, clone, "commit", "-q", "-m", "a local note")
	local := gitAs(t, clone, "rev-parse", "HEAD")
	if line, _ := rosterBehind(ctx, envDirs(t), nil, roster, true); !strings.HasPrefix(line, "roster has diverged from origin/main (1 ahead, 1 behind), not applied (") {
		t.Errorf("a diverged clone: %q", line)
	}
	if now := gitAs(t, clone, "rev-parse", "HEAD"); now != local || now == head {
		t.Errorf("the diverged clone moved: %s, was %s", now, local)
	}

	gitAs(t, clone, "reset", "-q", "--hard", "origin/main")
	if line, unread := rosterBehind(ctx, envDirs(t), nil, roster, true); line != "" || unread != "" {
		t.Errorf("a clone in step: %q %q", line, unread)
	}
	gitAs(t, clone, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone")
	if line, unread := rosterBehind(ctx, envDirs(t), nil, roster, false); line != "" || unread == "" {
		t.Errorf("an origin/HEAD naming no branch, a failed reading: %q %q", line, unread)
	}
	gitAs(t, clone, "remote", "set-head", "origin", "--delete")
	if line, unread := rosterBehind(ctx, envDirs(t), nil, roster, false); line != "" || unread != "" {
		t.Errorf("no origin/HEAD: %q %q", line, unread)
	}
	nested := filepath.Join(clone, "fleet", "skein.toml")
	_ = os.MkdirAll(filepath.Dir(nested), 0o700)
	_ = os.WriteFile(nested, []byte("cap = 1\n"), 0o600)
	gitAs(t, clone, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone")
	if line, unread := rosterBehind(ctx, envDirs(t), nil, nested, false); line != "" || unread != "" {
		t.Errorf("a roster below the top of its repo is not a roster clone's: %q %q", line, unread)
	}
	// P6, live: a roster clone that can't be fetched is not read as in step
	gitAs(t, clone, "remote", "set-head", "origin", "main")
	gitAs(t, clone, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))
	_ = os.Remove(filepath.Join(clone, ".git", "FETCH_HEAD"))
	for _, fetch := range []bool{true, false} {
		if line, unread := rosterBehind(ctx, envDirs(t), nil, roster, fetch); line != "" || !strings.HasPrefix(unread, "roster not fetched since ") || !strings.HasSuffix(unread, ", so its lag is not known") || rosterUnread(unread) != unread {
			t.Errorf("a clone that can't be fetched (fetch %v): %q %q", fetch, line, unread)
		}
	}
	alone := filepath.Join(t.TempDir(), "skein.toml")
	_ = os.WriteFile(alone, []byte("cap = 1\n"), 0o600)
	if line, unread := rosterBehind(ctx, envDirs(t), nil, alone, true); line != "" || unread != "" {
		t.Errorf("a roster in no clone: %q %q", line, unread)
	}
}

// A roster in a clone git cannot read is unread, not a roster in no clone,
// which says nothing.
//
// What it costs when this fails: the roster's clone breaks, what people push
// to it never applies, and no command says so (R5).
func TestARosterInACloneGitCannotReadIsUnread(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	roster := filepath.Join(root, "skein.toml")
	if err := os.WriteFile(roster, []byte("cap = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitAs(t, root, "init", "-q")
	gitAs(t, root, "config", "core.repositoryformatversion", "99")
	if line, unread := rosterBehind(t.Context(), paths.Dirs{}, nil, roster, false); line != "" || unread == "" {
		t.Errorf("line %q, unread %q, want the reading said to have failed", line, unread)
	}
}

// Roster lag through its callers: doctor and check name a roster whose clone is
// a commit behind its origin, with the round's own reason for leaving it; once its reading fails, doctor lists it as
// unread ("roster lag not read: ...") and check warns so; and check passes
// either way (R9).
//
// What it costs when this fails: the line is built and never reaches the
// person who runs doctor, or a reading that fails reads as in step there.
func TestDoctorAndCheckNameARosterBehindOrUnread(t *testing.T) {
	p := newProject(t, strings.Replace(fmt.Sprintf(twoAgents, 2), `reports_to = "hub", `, "", 1))
	dir := filepath.Dir(p.file)
	origin, seed := filepath.Join(t.TempDir(), "fleet.git"), filepath.Join(t.TempDir(), "seed")
	gitAs(t, dir, "init", "-q", "--bare", "-b", "main", origin)
	gitAs(t, dir, "init", "-q", "-b", "main")
	gitAs(t, dir, "add", "skein.toml")
	gitAs(t, dir, "commit", "-q", "-m", "a roster")
	gitAs(t, dir, "remote", "add", "origin", origin)
	gitAs(t, dir, "push", "-q", "-u", "origin", "main")
	gitAs(t, dir, "remote", "set-head", "origin", "main")
	gitAs(t, dir, "clone", "-q", origin, seed)
	b, _ := os.ReadFile(filepath.Join(seed, "skein.toml")) //nolint:gosec // the test's own roster
	_ = os.WriteFile(filepath.Join(seed, "skein.toml"), append(b, "# pushed later\n"...), 0o600)
	gitAs(t, seed, "commit", "-q", "-am", "a later roster")
	gitAs(t, seed, "push", "-q", "origin", "main")
	gitAs(t, dir, "fetch", "-q", "origin")

	r := ReadDoctor(context.Background(), time.Now, p.file)
	// the project's agents' folders are in its roster's clone, so the round
	// refuses it, and doctor says the round's reason, not that it moves it
	if w := strings.Join(r.Warnings, "\n"); !strings.Contains(w, "roster is 1 commit behind origin/main, not applied: it is also the main clone of a repo the roster's agents work in, or holds an agent's folder") || !strings.Contains(w, "a later roster") {
		t.Errorf("doctor's warnings:\n%s", w)
	}
	out, code := capture(t, func() int { return Check(p.file) })
	if code != 0 || !strings.Contains(out, "roster is 1 commit behind origin/main") {
		t.Errorf("check: exit %d\n%s", code, out)
	}

	gitAs(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone")
	r = ReadDoctor(context.Background(), time.Now, p.file)
	if u := strings.Join(r.Unread, "\n"); !strings.Contains(u, "roster lag not read: ") {
		t.Errorf("doctor's unread, a failed reading:\n%s", u)
	}
	if w := strings.Join(r.Warnings, "\n"); strings.Contains(w, "roster is") {
		t.Errorf("a failed reading was read as a lag:\n%s", w)
	}
	out, code = capture(t, func() int { return Check(p.file) })
	if code != 0 || !strings.Contains(out, "roster lag not read: ") {
		t.Errorf("check, a failed reading: exit %d\n%s", code, out)
	}
}

// The operator's ruling of 29 Oct (option A), the watch's step:
// a clean roster clone behind its origin is fast-forwarded, its roster file
// is the one pushed, and the fast-forward is logged to runs.jsonl with the
// commits it applied, so the round's reread runs on it. Left as they are,
// and named: a dirty clone, a diverged one, the main clone of a repo an
// agent works in, one holding an agent's folder, and one whose own config
// names a program a checkout runs (a smudge filter, which never runs).
// While another git holds the clone's index.lock it tries once, says so,
// and never touches the lock; the next round fast-forwards (#663's review).
//
// What it costs when this fails: the roster people pushed stays a day away
// from what the watch runs; or skein moves a checkout with a person's work
// in it, one an agent works in, or one another git is writing; or the watch
// runs a program a clone's config planted, as its own user.
func TestTheWatchFastForwardsACleanRosterAndLeavesOneWithWorkOfItsOwn(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	ctx := context.Background()
	resolved := func(p string) string { r, _ := filepath.EvalSymlinks(p); return r } // /var is /private/var on a Mac

	roster, clone := staleRoster(t)
	applied, behind, _ := rosterCurrent(ctx, envDirs(t), rosterOf(t, roster))
	if behind != "" || !strings.Contains(applied, "fast-forwarded the roster's clone "+resolved(clone)+" to origin/main: 1 commit applied (") || !strings.Contains(applied, "the cap is 2") {
		t.Fatalf("a clean clone behind: %q %q", applied, behind)
	}
	if b, _ := os.ReadFile(roster); !strings.Contains(string(b), "cap = 2") { //nolint:gosec // the test's own roster
		t.Errorf("the roster after the fast-forward: %q", b)
	}
	lines, _, err := ledger.Read(envDirs(t), "tidy")
	if err != nil || len(lines) != 1 || lines[0].Action != ledger.FastForwarded || lines[0].Reason != applied {
		t.Errorf("runs.jsonl: %v %+v", err, lines)
	}
	if applied, behind, _ := rosterCurrent(ctx, envDirs(t), rosterOf(t, roster)); applied != "" || behind != "" {
		t.Errorf("a clone in step: %q %q", applied, behind)
	}

	left := func(name, clone string, f *domainroster.Formation, want string) {
		t.Helper()
		head := gitAs(t, clone, "rev-parse", "HEAD")
		applied, behind, _ := rosterCurrent(ctx, envDirs(t), f)
		if applied != "" || !strings.Contains(behind, want) {
			t.Errorf("%s: %q %q, want %q", name, applied, behind, want)
		}
		if !strings.Contains(want, "fast-forward failed") && strings.Contains(behind, "the fast-forward failed:") {
			t.Errorf("%s: a refusal, nothing tried, reads as a failure: %q", name, behind)
		}
		if gitAs(t, clone, "rev-parse", "HEAD") != head {
			t.Errorf("%s: the clone moved", name)
		}
	}

	roster, clone = staleRoster(t)
	f := rosterOf(t, roster)
	f.Clones = map[string]string{"me/tidy": clone} // the roster sits in the main clone builder works in
	left("an agents' main clone", clone, f, "it is also the main clone of a repo the roster's agents work in")

	roster, clone = staleRoster(t)
	f = rosterOf(t, roster)
	f.Agents[0].Dir = filepath.Join(clone, "agents", "builder") // an agent's own folder in it
	left("a clone holding an agent's folder", clone, f, "or holds an agent's folder, which skein does not move")

	// The agent's folder, not made yet, named through a link into
	// the clone, as /var is /private/var on a Mac: still in it, still refused
	roster, clone = staleRoster(t)
	f = rosterOf(t, roster)
	link := filepath.Join(t.TempDir(), "via")
	if err := os.Symlink(clone, link); err != nil {
		t.Fatal(err)
	}
	f.Agents[0].Dir = filepath.Join(link, "agents", "builder")
	left("an agent's folder through a link into the clone", clone, f, "or holds an agent's folder, which skein does not move")

	roster, clone = staleRoster(t)
	marker := filepath.Join(t.TempDir(), "smudged")
	gitAs(t, clone, "config", "filter.evil.smudge", "touch '"+filepath.ToSlash(marker)+"'; cat")
	_ = os.WriteFile(filepath.Join(clone, ".git", "info", "attributes"), []byte("* filter=evil\n"), 0o600)
	left("a smudge filter in its config", clone, rosterOf(t, roster), "skein does not fast-forward it: its own config sets filter.evil.smudge, which names a program a checkout would run")
	if _, err := os.Stat(marker); err == nil {
		t.Error("the clone's smudge filter ran")
	}

	roster, clone = staleRoster(t)
	_ = os.WriteFile(roster, []byte("cap = 3\n"), 0o600)
	left("a dirty clone", clone, rosterOf(t, roster), "not applied: skein.toml is changed and not committed")
	if b, _ := os.ReadFile(roster); string(b) != "cap = 3\n" { //nolint:gosec // the test's own roster
		t.Errorf("the dirty roster was changed: %q", b)
	}

	roster, clone = staleRoster(t)
	gitAs(t, clone, "commit", "-q", "--allow-empty", "-m", "a local commit")
	left("a diverged clone", clone, rosterOf(t, roster), "roster has diverged from origin/main (1 ahead, 1 behind), not applied")

	roster, clone = staleRoster(t)
	lock := filepath.Join(clone, ".git", "index.lock")
	if err := os.WriteFile(lock, []byte("another git's"), 0o600); err != nil {
		t.Fatal(err)
	}
	left("a held lock", clone, rosterOf(t, roster), "not applied: the fast-forward failed: another git holds "+filepath.Join(resolved(clone), ".git", "index.lock")+": another git holds its lock, the roster is fast-forwarded at a later round")
	if b, err := os.ReadFile(lock); err != nil || string(b) != "another git's" { //nolint:gosec // the test's own lock
		t.Errorf("the lock was touched: %q %v", b, err)
	}
	_ = os.Remove(lock) // the other git ends, and takes its lock out
	if applied, behind, _ := rosterCurrent(ctx, envDirs(t), rosterOf(t, roster)); behind != "" || !strings.Contains(applied, "1 commit applied") {
		t.Errorf("the next round, the lock gone: %q %q", applied, behind)
	}
}

// rosterCurrent is the round's step on f's roster clone, as its three
// lines: rosterStepOf's, taken by skein.
func rosterCurrent(ctx context.Context, d paths.Dirs, f *domainroster.Formation) (applied, line, unread string) {
	s := rosterStepOf(ctx, d, f, plan.BySkein)
	return s.Applied, s.Line, s.Unread
}

// rosterOf is a formation at roster, which rosterCurrent takes: its project
// acme and its file roster, with no agents in a repo of its own.
func rosterOf(t *testing.T, roster string) *domainroster.Formation {
	t.Helper()
	f, err := rostertree.ParseRoster(roster, []byte(soloRoster))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// realOf is p by its real path, as the guards read it (lifecycle.Resolved): /var is
// /private/var on a Mac.
func realOf(t *testing.T, p string) string {
	t.Helper()
	r, err := lifecycle.Resolved(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// sameFolder says it can't tell for a folder it can't resolve, never
// "the same" or "another", and within takes such a folder as inside, so the
// roster's clone is not fast-forwarded over an agent's folder.
//
// What it costs when this fails: the roster's clone is fast-forwarded over an agent's folder that could not be resolved.
func TestAFolderThatCantBeResolvedIsNeitherTheSameNorAnother(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, l := range [][2]string{{"loop2", "loop1"}, {"loop1", "loop2"}} {
		if err := os.Symlink(filepath.Join(dir, l[0]), filepath.Join(dir, l[1])); err != nil {
			t.Fatal(err)
		}
	}
	looped := filepath.Join(dir, "loop1", "x")
	if same, err := lifecycle.SameFolder(looped, looped); err == nil || same {
		t.Errorf("a loop: same %v, err %v", same, err)
	}
	if !lifecycle.MaybeWithin(dir, looped) {
		t.Error("a folder that can't be resolved was read as outside the clone")
	}
	if same, err := lifecycle.SameFolder(dir, dir+"/."); err != nil || !same {
		t.Errorf("one folder: same %v, err %v", same, err)
	}
}

// One folder named in another case is one folder where the system says it is,
// and the clone the roster's agents work in is refused by either name; where
// the other case is no folder, or another, it is not the same.
//
// What it costs when this fails: a person types a clone's path in another
// case in machine.toml, and the round moves the checkout the agents'
// worktrees hang off.
func TestAFolderNamedInAnotherCaseIsTheSameWhereTheSystemSaysSo(t *testing.T) {
	t.Parallel()
	roster, clone := staleRoster(t)
	upper := filepath.Join(filepath.Dir(clone), strings.ToUpper(filepath.Base(clone)))
	here, err := os.Stat(clone)
	if err != nil {
		t.Fatal(err)
	}
	there, err := os.Stat(upper)
	want := err == nil && os.SameFile(here, there)
	if same, err := lifecycle.SameFolder(clone, upper); err != nil || same != want {
		t.Errorf("%s and %s: same %v, err %v, the system says %v", clone, upper, same, err, want)
	}
	f := rosterOf(t, roster)
	f.Clones = map[string]string{"me/tidy": upper}
	if got := agentsClone(paths.Dirs{Data: isolate.TempDir(t)}, f, clone); got != want {
		t.Errorf("the agents' clone named %s: refused %v, want %v", upper, got, want)
	}
	gitAs(t, clone, "fetch", "-q", "origin")
	if line, unread := rosterBehind(t.Context(), paths.Dirs{}, nil, filepath.Join(upper, "skein.toml"), false); want && (line == "" || unread != "") {
		t.Errorf("a roster named %s, its clone behind: %q %q", upper, line, unread)
	}
}

// A person's change to a tracked file after the round's last reading, which
// the watch's process kept since no git file moved, is what the round says
// keeps the clone where it is, at every round and not once.
//
// What it costs when this fails: every round of a long watch says the clone
// changed while it was read, and never names the file a person must commit.
func TestTheRoundNamesAChangeMadeSinceItsKeptReading(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", isolate.TempDir(t))
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	swap(t, &GitWrite, workspace.GitWrite(gitwrite.Writer{}))
	roster, clone := staleRoster(t)
	gitAs(t, clone, "fetch", "-q", "origin")
	// every file the reading rests on is old, so the reading is kept
	old := time.Now().Add(-time.Hour)
	if err := filepath.WalkDir(clone, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, old, old)
	}); err != nil {
		t.Fatal(err)
	}
	gitAs(t, clone, "status", "--porcelain") // the index's stats match the files again
	if err := os.Chtimes(filepath.Join(clone, ".git", "index"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(clone, ".git"), old, old); err != nil {
		t.Fatal(err)
	}
	if l, err := gitread.KeptLag(t.Context(), clone); err != nil || !l.FastForward() {
		t.Fatalf("clean and behind: %+v %v", l, err)
	}
	if err := os.WriteFile(roster, []byte("cap = 33\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := gitread.KeptLag(t.Context(), clone); err != nil || !l.FastForward() {
		t.Fatalf("the reading was not kept, so this proves nothing: %+v %v", l, err)
	}
	for i := range 2 {
		s := rosterStepOf(t.Context(), envDirs(t), rosterOf(t, roster), plan.BySkein)
		if s.Applied != "" || !strings.Contains(s.Line, "not applied: skein.toml is changed and not committed") || !strings.Contains(s.Why, "skein.toml is changed and not committed") {
			t.Errorf("round %d: %+v", i+1, s)
		}
	}
	if b, _ := os.ReadFile(roster); string(b) != "cap = 33\n" {
		t.Errorf("the person's change after the rounds: %q", b)
	}
}
