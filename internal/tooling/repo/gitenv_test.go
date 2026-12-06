package repo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// A git hook exports GIT_DIR, and a git run under it that is not given the
// folder's own repository reads or writes the hook's: `git init` in a temp
// folder re-initialised the shared clone and set its core.bare (#210).
var runsGit = regexp.MustCompile("(?m)^[^`]*exec\\.Command(Context)?\\([^)]*\"git\"")

// scrubs is what a file that runs git must hold: go-testkit's Clean, which
// leaves out a run's GIT_ variables (B-656), or its own removal of every
// GIT_ variable.
func scrubs(src string) bool {
	return strings.Contains(src, "testkit.Clean(") || strings.Contains(src, `HasPrefix(kv, "GIT_")`)
}

// unscrubbed is whether src runs git and does not scrub the environment.
func unscrubbed(src string) bool { return runsGit.MatchString(src) && !scrubs(src) }

// The shape that did it (#210): a test that ran `git init` and `git remote
// add` bare, so under the pre-push hook they reinitialised the shared clone.
// The scan must be red on it, green on the scrubbed form, and silent on a
// string that only mentions the call.
func TestTheScanCatchesABareGitInit(t *testing.T) {
	bare := "package x\n\nfunc setup(dir string) {\n\texec.Command(\"git\", \"init\", \"-q\", dir).Run()\n\texec.Command(\"git\", \"-C\", dir, \"remote\", \"add\", \"origin\", \"u\").Run()\n}\n"
	scrubbed := "package x\n\nfunc setup(dir string) {\n\tc := exec.Command(\"git\", \"init\", \"-q\", dir)\n\tc.Env = testkit.Clean(os.Environ())\n}\n"
	mention := "package x\n\nvar src = `exec.Command(\"git\", \"init\")`\n"
	for name, c := range map[string]struct {
		src  string
		want bool
	}{"a bare git init": {bare, true}, "the scrubbed form": {scrubbed, false}, "a string that names it": {mention, false}} {
		if got := unscrubbed(c.src); got != c.want {
			t.Errorf("%s: unscrubbed = %v, want %v", name, got, c.want)
		}
	}
}

// What it costs when this fails: a push from a worktree breaks every other
// agent's push until a person notices the shared clone went bare.
func TestEveryFileThatRunsGitScrubsTheHooksRepository(t *testing.T) {
	tree := repoTree(t)
	n := 0
	for _, p := range filesIn(t, func(rel string) bool { return strings.HasSuffix(rel, ".go") }) {
		src := string(tree[p].Data)
		// remote.go and the other gitread readers pass -C and read only; the
		// rule is for the files that start a repository, which are tests.
		if runsGit.MatchString(src) && !strings.HasSuffix(p, "internal/tooling/repo/gitenv_test.go") {
			n++
			if unscrubbed(src) {
				t.Errorf("%s runs git without testkit.Clean(os.Environ())", p)
			}
		}
	}
	if n == 0 {
		t.Error("no file runs git, so this checked nothing")
	}
}

// A git hook exports GIT_DIR, and a test that starts a repository in its own
// folder with git's environment as it came wrote to the repository the hook
// named (G-466, #210). The helper tests use for that, testkit.Clean(os.Environ()), is
// run in a child of this test binary whose environment
// names a decoy as GIT_DIR, on a repository made in the test's own folder:
// the decoy's config is the same after, and the folder holds the repository.
// The control runs the same git with the environment as it came and must
// change the decoy, so the test is red where a helper stops scrubbing.
//
// What it costs when this fails: a test that starts a repository in a
// temp folder rewrites the repository the pushing hook named, and the shared
// clone goes core.bare=true (#210).
func TestTheGitHelpersLeaveTheHooksRepositoryAlone(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		name     string
		scrubbed bool
	}{{"scrubbed", true}, {"unscrubbed control", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			decoy := filepath.Join(t.TempDir(), "decoy")
			work := filepath.Join(t.TempDir(), "work")
			init := exec.CommandContext(context.Background(), "git", "init", "-q", decoy)
			init.Env = testkit.Clean(os.Environ())
			if out, err := init.CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			config := filepath.Join(decoy, ".git", "config")
			before, err := os.ReadFile(config) //nolint:gosec // the decoy just made
			if err != nil {
				t.Fatal(err)
			}
			child := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestGitHelpersChild$", "-test.count=1")
			child.Env = append(testkit.Clean(os.Environ()), "DECOY_GIT_DIR="+filepath.Join(decoy, ".git"), "HELPER_WORK="+work)
			if !c.scrubbed {
				child.Env = append(child.Env, "HELPER_UNSCRUBBED=1")
			}
			out, err := child.CombinedOutput()
			if err != nil && c.scrubbed {
				t.Fatalf("the helpers' child: %v\n%s", err, out)
			}
			after, err := os.ReadFile(config) //nolint:gosec // the decoy just made
			if err != nil {
				t.Fatal(err)
			}
			_, noRepo := os.Stat(filepath.Join(work, ".git"))
			// the decoy is touched when its config moved, or the repository
			// meant for the folder is not there: git init went to GIT_DIR
			touched := !bytes.Equal(before, after) || noRepo != nil
			if touched == c.scrubbed {
				t.Errorf("decoy touched = %v, want %v (folder's repository: %v):\n%s\n--- config was\n%s\n--- child\n%s", touched, !c.scrubbed, noRepo, after, before, out)
			}
		})
	}
}

// TestGitHelpersChild is the child of the test above: with GIT_DIR naming a
// decoy, as a hook leaves it, it starts a repository in HELPER_WORK, commits
// and reads its status, through the helpers or, as the control, with git's
// environment as it came. It is a test of nothing run on its own.
func TestGitHelpersChild(t *testing.T) {
	decoy, work := os.Getenv("DECOY_GIT_DIR"), os.Getenv("HELPER_WORK")
	if decoy == "" || work == "" {
		t.Skip("the child of TestTheGitHelpersLeaveTheHooksRepositoryAlone")
	}
	t.Setenv("GIT_DIR", decoy)
	env := func() []string { return testkit.Clean(os.Environ()) }
	if os.Getenv("HELPER_UNSCRUBBED") != "" {
		env = os.Environ
	}
	run := func(args ...string) {
		c := exec.CommandContext(context.Background(), "git", args...)
		c.Env = env()
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", work)
	run("-C", work, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	run("-C", work, "status", "--porcelain")
}

// startsGit is whether a non-test source file starts git itself: none may,
// since every git skein runs goes through gitrun (#3541), which pins what a
// repository's config could run (#231).
func startsGit(path, src string) bool {
	return !strings.HasSuffix(path, "_test.go") && runsGit.MatchString(src)
}

// What it costs when this fails: a read of an agent's worktree runs the
// program its config names, as the watch's user, around every guard.
func TestEveryGitSkeinRunsGoesThroughGitrun(t *testing.T) {
	t.Parallel()
	// the shape that would do it: a second place that starts git
	if !startsGit("internal/x/x.go", "package x\n\nvar _ = exec.Command(\"git\", \"status\")\n") {
		t.Fatal("the scan does not see a source file that starts git itself")
	}
	if !startsGit("internal/adapters/gitread/gitread.go", "package gitread\n\nvar _ = exec.CommandContext(ctx, \"git\", argv...)\n") {
		t.Fatal("the scan lets gitread start git itself, around gitrun")
	}
	if startsGit("internal/x/x_test.go", "exec.Command(\"git\")") {
		t.Fatal("the scan refuses a test")
	}
	tree := repoTree(t)
	for _, p := range filesIn(t, func(rel string) bool { return strings.HasSuffix(rel, ".go") }) {
		if startsGit(p, string(tree[p].Data)) {
			t.Errorf("%s starts git itself: run it through gitrun (gitread.Git)", p)
		}
	}
}
