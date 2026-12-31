package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// The Taskfile's version leaves the index alone. Every task run the
// gates start reads it, side by side, and git describe --dirty refreshes
// the index under index.lock whatever GIT_OPTIONAL_LOCKS says: one stopped
// holding it leaves the lock, and the next git add in that worktree
// refuses. A refresh that takes the lock writes the index, so the test
// stales a tracked file's stat and holds that the index is not written,
// with the Taskfile's own lines, in a repository of its own.
//
// What it costs when this fails: a worktree whose git add and commit
// refuse after a check, until someone removes the lock by hand.
func TestTheVersionLeavesTheIndexAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	tf, err := os.ReadFile(filepath.Join("..", "..", "..", "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// git's stamp, DESCRIBED's sh (VERSION takes it where the command line
	// names none), a folded block: its lines joined by a space, as YAML reads them
	_, after, ok := strings.Cut(string(tf), "\n  DESCRIBED:\n    sh: >-\n")
	var lines []string
	for l := range strings.SplitSeq(after, "\n") {
		if !ok || !strings.HasPrefix(l, "      ") {
			break
		}
		lines = append(lines, strings.TrimSpace(l))
	}
	if len(lines) == 0 {
		t.Fatal("the Taskfile's DESCRIBED lines, git's stamp, are not where this test reads them")
	}
	script := strings.Join(lines, " ")
	if strings.Contains(script, "--dirty") {
		t.Errorf("the version runs git describe --dirty, which writes the index: %s", script)
	}
	dir := t.TempDir()
	// the check runs under the pre-push hook, whose GIT_DIR names the
	// pushing repository: a decoy here, so a git that reads it writes
	// nothing real, and the test says so (testkit.Clean's rule).
	decoy := t.TempDir()
	t.Setenv("GIT_DIR", decoy)
	t.Setenv("GIT_WORK_TREE", decoy)
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // a test's own repository
		c.Env = append(testkit.Clean(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	git("add", "a.txt")
	git("commit", "-qm", "a")
	sha := git("rev-parse", "--short=7", "HEAD")
	version := func() string {
		t.Helper()
		c := exec.Command("sh", "-c", script) //nolint:noctx,gosec // the Taskfile's own line, in a test's own repository
		c.Dir = dir
		c.Env = untagged(testkit.Clean(os.Environ()))
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("the version line: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// the index older than the file's stat, so a refresh would rewrite it
	index := filepath.Join(dir, ".git", "index")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(index, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, want := version(), "v0.0.0-"+sha; got != want {
		t.Errorf("a clean tree: %q, want %q", got, want)
	}
	if st, err := os.Stat(index); err != nil || !st.ModTime().Equal(old) {
		t.Errorf("the version wrote the index (%v), so it took index.lock", err)
	}
	if ents, err := os.ReadDir(decoy); err != nil || len(ents) > 0 {
		t.Errorf("git wrote the repository GIT_DIR names (%v)", err)
	}
	if err := os.WriteFile(file, []byte("b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := version(), "v0.0.0-"+sha+"-dirty"; got != want {
		t.Errorf("a changed tree: %q, want %q", got, want)
	}
}

// The scripts a push runs read git with optional locks off. git status
// and diff refresh the index under index.lock, and a script stopped there, a
// gate killed with its push, leaves the lock.
//
// What it costs when this fails: the same refused git add as above, from the
// pre-push hook and the scripts it starts.
func TestThePushScriptsTakeNoOptionalLocks(t *testing.T) {
	// The Taskfile's members and the hooks' task (hatch hook sets it there too); the
	// scripts that set it on their own are its tasks now.
	tf, err := os.ReadFile(filepath.Join("..", "..", "..", "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tf), "\nenv:\n  GIT_OPTIONAL_LOCKS: '0'\n") {
		t.Error("the Taskfile does not set GIT_OPTIONAL_LOCKS=0 for its members, so a member's git status can take the index lock")
	}
}

// untagged is env without what a release run hands the run under it: a
// VERSION given to it beats the Taskfile's own, so a test of that version
// would read the release's.
func untagged(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "MAKEFLAGS", "MFLAGS", "MAKEOVERRIDES", "VERSION", "COMMIT":
			continue
		}
		out = append(out, kv)
	}
	return out
}
