package acceptance

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv/gittest"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Through the binary: three agents whose folders skein added as
// worktrees of the project's main clone, and a fourth whose folder is a
// clone of its own that skein did not make. remove of the one clean and
// pushed names its worktree in the plan (R1) and removes it on --apply; the
// one with a file not committed and the one with a commit not pushed are
// refused, each naming what is unsaved, and keep their folders; and the
// clean clone skein did not make stays, and says why. The main clone is
// whole at the end.
//
// What it costs when this fails: remove deletes work never committed or
// never pushed, or a folder a person made, or leaves behind a worktree for
// every agent it ever took out.
func TestRemoveRetiresOnlyACleanPushedWorktreeSkeinAdded(t *testing.T) {
	t.Parallel()
	mustLook(t, "git")
	dir, env, run := grown(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	for _, a := range []string{"clean", "dirty", "ahead", "own"} {
		if r := run("agent", "add", a, "--kind", "e2e", "--apply"); r.Code != 0 {
			t.Fatalf("add %s: exit %d:\n%s", a, r.Code, r.Out())
		}
	}
	home := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy")
	agents, main := filepath.Join(home, "agents"), filepath.Join(home, "repos", "me", "tidy")
	clitest.Pushed(t, main)
	for _, a := range []string{"clean", "dirty", "ahead"} {
		gitAt(t, main, "push", "-q", "origin", "HEAD:refs/heads/skein/"+a)
		gitAt(t, main, "fetch", "-q", "origin")
		gitAt(t, main, "worktree", "add", "-q", "--track", "-b", "skein/"+a, filepath.Join(agents, a), "origin/skein/"+a)
	}
	clitest.Pushed(t, filepath.Join(agents, "own"))
	if err := os.WriteFile(filepath.Join(agents, "dirty", "notes.txt"), []byte("not saved\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "ahead", "work.txt"), []byte("committed, not pushed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitAt(t, filepath.Join(agents, "ahead"), "add", "work.txt")
	gitAt(t, filepath.Join(agents, "ahead"), "commit", "-q", "-m", "work")

	if r := run("agent", "remove", "clean", "--dry-run"); r.Code != 0 || !strings.Contains(r.Out(), "the worktree "+filepath.Join(agents, "clean")+"  skein added it, and it is clean and pushed") {
		t.Errorf("remove clean, the plan: exit %d:\n%s", r.Code, r.Out())
	}
	if !exists(filepath.Join(agents, "clean")) {
		t.Fatal("the dry run removed the worktree (R1)")
	}
	if r := run("agent", "remove", "clean", "--yes"); r.Code != 0 {
		t.Errorf("remove clean: exit %d:\n%s", r.Code, r.Out())
	}
	if exists(filepath.Join(agents, "clean")) || strings.Contains(gitAt(t, main, "worktree", "list"), filepath.Join(agents, "clean")) {
		t.Errorf("the clean, pushed worktree is still there, or the main clone still lists it")
	}

	for a, unsaved := range map[string]string{"dirty": "notes.txt", "ahead": "1 commit"} {
		was, _ := os.ReadFile(filepath.Join(dir, "skein.toml"))
		r := run("agent", "remove", a, "--yes")
		if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), unsaved) {
			t.Errorf("remove %s: exit %d, want it refused naming %q:\n%s", a, r.Code, unsaved, r.Out())
		}
		if !exists(filepath.Join(agents, a)) {
			t.Errorf("the refused remove of %s deleted its worktree", a)
		}
		if now, _ := os.ReadFile(filepath.Join(dir, "skein.toml")); string(now) != string(was) {
			t.Errorf("the refused remove of %s wrote the roster", a)
		}
	}
	if !exists(filepath.Join(agents, "dirty", "notes.txt")) {
		t.Error("the file not committed is gone")
	}

	r := run("agent", "remove", "own", "--yes")
	if r.Code != 0 || !strings.Contains(r.Out(), "stays") || !strings.Contains(r.Out(), "no worktree of") {
		t.Errorf("remove own: exit %d, want its folder kept and why:\n%s", r.Code, r.Out())
	}
	if !exists(filepath.Join(agents, "own", ".git")) {
		t.Error("the clone skein did not make is gone")
	}
	if gitAt(t, main, "status", "--porcelain") != "" || !exists(filepath.Join(main, ".git")) {
		t.Error("the main clone is not whole")
	}
}

// gitAt runs the host's git in dir, with none of the host's configuration
// (gittest.Git), and is what it printed.
func gitAt(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.CommandContext(t.Context(), gittest.GitPath(t), append([]string{"-C", dir}, args...)...) //nolint:gosec // the host's git, in the test's own repository
	c.Env = gittest.Git(isolate.TempDir(t))
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// exists is whether p is there.
func exists(p string) bool { _, err := os.Lstat(p); return err == nil }
