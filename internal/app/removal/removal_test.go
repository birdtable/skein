package removal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// agentTree is an agent's two roots under one folder, with a file in each
// and a folder outside both: scratch, and a worktree with git's folder,
// a tracked src/main.go and an ignored out/bin. tracked is git's reading
// of the worktree, from a list.
type agentTree struct {
	base, scratch, worktree, outside string
}

func newAgentTree(t *testing.T, withGit bool) agentTree {
	t.Helper()
	base := isolate.TempDir(t)
	a := agentTree{base: base, scratch: filepath.Join(base, "scratch"), worktree: filepath.Join(base, "wt"), outside: filepath.Join(base, "elsewhere")}
	files := []string{"scratch/notes.md", "wt/src/main.go", "wt/out/bin", "elsewhere/keep.txt"}
	if withGit {
		files = append(files, "wt/.git/config")
	}
	for _, f := range files {
		write(t, filepath.Join(base, f))
	}
	return a
}

func write(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(filepath.Base(p)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// deps reads the tree's files as skein clear does, with git's reading
// faked: src and what is under it is tracked.
func (a agentTree) deps() Deps {
	d := Wired(a.worktree, func(_ context.Context, _, rel string) (bool, error) {
		return rel == "src" || strings.HasPrefix(rel, "src"+string(filepath.Separator)), nil
	})
	d.Scratch, d.Worktree = a.scratch, a.worktree
	return d
}

func there(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Lstat(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// planOf is args' plan, which must be read.
func planOf(t *testing.T, d Deps, args ...string) Plan {
	t.Helper()
	p, err := PlanFor(context.Background(), d, args)
	if err != nil {
		t.Fatalf("PlanFor(%q): %v", args, err)
	}
	return p
}

// A variable that expanded empty reaches skein clear as an empty path, and
// is refused with the rest of the call: rm -rf "$S/" with S unset is the
// removal of /, and here it is a refusal that removes nothing, not even
// the call's other paths.
//
// What it costs when this fails: a script's unset variable removes the
// agent's home, or the paths beside it go while the call says refused.
func TestAnEmptyPathRefusesTheWholeCallAndNothingGoes(t *testing.T) {
	t.Parallel()
	a := newAgentTree(t, true)
	p := planOf(t, a.deps(), filepath.Join(a.scratch, "notes.md"), "", "  ")
	if len(p.Refused) != 2 || p.Removes() {
		t.Fatalf("an empty path and a blank one: refused %v, removes %v; want both refused and nothing removed", p.Refused, p.Removes())
	}
	if !strings.Contains(p.Why(), "empty path") {
		t.Errorf("the refusal says %q, want the empty path named", p.Why())
	}
	if errs := ApplyWired(p); errs != nil || !there(t, filepath.Join(a.scratch, "notes.md")) {
		t.Errorf("a refused plan applied (%v): the scratch's file is gone", errs)
	}
}

// /, . and .., the roots themselves and a folder holding them are
// refused: skein clear removes what is in the agent's folders, never a
// folder itself or anything above it. ~ is such a folder, as the agents'
// folders are under the person's home: the tree's base stands for it.
//
// What it costs when this fails: rm -rf ~ or rm -rf "$W/.." through skein
// clear takes the agent's whole worktree, or the person's home.
func TestTheRootsHomeAndWhatHoldsThemAreRefused(t *testing.T) {
	t.Parallel()
	a := newAgentTree(t, true)
	for _, arg := range []string{"/", ".", "..", a.scratch, a.worktree, a.base, a.scratch + "/.", a.worktree + "/src/.."} {
		p := planOf(t, a.deps(), arg)
		if len(p.Refused) != 1 || len(p.Items) != 0 {
			t.Errorf("%q: plan %+v, want it refused", arg, p)
		}
	}
	if !there(t, filepath.Join(a.worktree, "src", "main.go")) {
		t.Error("a refusal removed a file")
	}
}

// A path whose folder is a link out of the agent's roots is refused, since
// where it is decides, not how it was named; a link inside the roots to
// anywhere is the agent's own and goes as a link, what it points at kept.
//
// What it costs when this fails: a link in the worktree to $HOME lets
// skein clear link/* remove the home, or a scratch link to a shared folder
// takes that folder with it.
func TestALinkOutOfTheTreeIsRefusedAndALinkItselfGoesAsALink(t *testing.T) {
	t.Parallel()
	a := newAgentTree(t, true)
	if err := os.Symlink(a.outside, filepath.Join(a.worktree, "away")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a.outside, filepath.Join(a.scratch, "home")); err != nil {
		t.Fatal(err)
	}

	through := planOf(t, a.deps(), "away/keep.txt")
	if len(through.Refused) != 1 || !strings.Contains(through.Why(), "through a link") {
		t.Fatalf("a path through a link out of the worktree: %+v, want it refused naming the link", through)
	}

	link := filepath.Join(a.scratch, "home")
	p := planOf(t, a.deps(), link, "away")
	if len(p.Refused) != 0 || len(p.Items) != 2 {
		t.Fatalf("the links themselves: %+v, want both to go", p)
	}
	for _, it := range p.Items {
		if it.Files != 1 || it.Bytes != 0 {
			t.Errorf("%s weighs %d bytes in %d files, want a link's one entry and not what it points at", it.Arg, it.Bytes, it.Files)
		}
	}
	if p.Items[0].Root != RootScratch || p.Items[1].Root != RootWorktree {
		t.Errorf("roots %s and %s, want scratch and worktree", p.Items[0].Root, p.Items[1].Root)
	}
	if errs := ApplyWired(p); errs != nil {
		t.Fatal(errs)
	}
	if there(t, link) || there(t, filepath.Join(a.worktree, "away")) {
		t.Error("a link is still there after its removal")
	}
	if !there(t, filepath.Join(a.outside, "keep.txt")) {
		t.Error("the removal of a link removed what it pointed at")
	}
}

// In the worktree a file git tracks, a folder holding one, and git's own
// folder are refused, and an ignored or untracked path goes.
//
// What it costs when this fails: skein clear src removes the agent's
// uncommitted work, or .git, or it refuses the build output it exists to
// clear.
func TestATrackedFileIsRefusedAndAnIgnoredOneGoes(t *testing.T) {
	t.Parallel()
	a := newAgentTree(t, true)
	for _, arg := range []string{"src/main.go", "src", ".git", ".git/config"} {
		p := planOf(t, a.deps(), arg)
		if len(p.Refused) != 1 {
			t.Errorf("%q: %+v, want it refused", arg, p)
		}
	}
	if p := planOf(t, a.deps(), "src"); !strings.Contains(p.Why(), insteadGitRm) {
		t.Errorf("a tracked folder's refusal says %q, want it to name git rm", p.Why())
	}

	p := planOf(t, a.deps(), "out", "gone.txt")
	if !p.Removes() || len(p.Items) != 2 || !p.Items[1].Gone {
		t.Fatalf("an ignored folder and a path that is not there: %+v, want the folder to go and the other said gone", p)
	}
	if errs := ApplyWired(p); errs != nil {
		t.Fatal(errs)
	}
	if there(t, filepath.Join(a.worktree, "out")) || !there(t, filepath.Join(a.worktree, "src", "main.go")) {
		t.Error("the ignored folder is still there, or the tracked file is gone")
	}
}

// An instance's folder is no git worktree: git is not asked, and nothing in
// it is tracked; a git that could not answer for a real worktree refuses.
//
// What it costs when this fails: an instance can clear nothing of its own,
// or a worktree whose git can't be read loses a tracked file.
func TestAFolderWithNoGitTracksNothingAndAnUnreadGitRefuses(t *testing.T) {
	t.Parallel()
	for _, withGit := range []bool{false, true} {
		a := newAgentTree(t, withGit)
		d := a.deps()
		d.Tracked = func(context.Context, string, string) (bool, error) { return false, errors.New("not a git repository") }
		p := planOf(t, d, "out")
		if withGit == p.Removes() {
			t.Errorf("with .git %v: %+v; want a folder with none to clear and one with an unread git to refuse", withGit, p)
		}
	}
}
