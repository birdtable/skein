package lifecycle

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// removes records each worktree it is asked to remove.
type removes struct {
	asked []string
	err   error
}

func (r *removes) WorktreeRemove(_ context.Context, main, dir string) error {
	r.asked = append(r.asked, main+" "+dir)
	return r.err
}

// settled is a reading of a folder: n changed files and m unpushed
// commits, stood down.
func settled(n, m int) spec.Settled {
	return spec.Settled{Agent: "builder-2", Dirty: &n, Unpushed: &m, StoodDown: true}
}

// The case table, each row once: a worktree skein added under the agents
// folder, clean and pushed, is removed; one with a changed file or an
// unpushed commit, or not stood down, or read as nothing, is kept and says
// what is unsaved; so is a dir the roster names, an agent with no
// repository, a folder a launcher made, one that is no worktree of the
// main clone, one outside the agents folder and the main clone itself; and
// a folder not there is neither.
//
// What it costs when this fails: a remove deletes work not committed or not
// pushed, or a folder skein never made: a person's own checkout, or the
// main clone every agent's folder hangs off (R3).
func TestOnlyACleanPushedWorktreeSkeinAddedIsRemoved(t *testing.T) {
	t.Parallel()
	unread := spec.Settled{Agent: "builder-2", StoodDown: true}
	notDown := settled(0, 0)
	notDown.StoodDown = false
	for _, c := range []struct {
		name   string
		w      func(Want) Want
		found  Found
		caps   spec.LauncherCaps
		s      spec.Settled
		remove bool
		kept   string
	}{
		{name: "clean and pushed", found: WorktreeOfMain, s: settled(0, 0), remove: true},
		{name: "a changed file", found: WorktreeOfMain, s: settled(1, 0), kept: "dirty (1 file)"},
		{name: "an unpushed commit", found: WorktreeOfMain, s: settled(0, 2), kept: "2 commits unpushed"},
		{name: "not stood down", found: WorktreeOfMain, s: notDown, kept: "not stood down"},
		{name: "a reading not taken", found: WorktreeOfMain, s: unread, kept: "unread"},
		{name: "a dir the roster names", w: func(w Want) Want { w.Adopted = true; return w }, found: WorktreeOfMain, s: settled(0, 0), kept: "skein did not make"},
		{name: "no repository", w: func(w Want) Want { w.Repo = ""; return w }, found: WorktreeOfMain, s: settled(0, 0), kept: "names no repository"},
		{name: "a launcher's own folder", found: WorktreeOfMain, caps: spec.LauncherCaps{Workspace: true}, s: settled(0, 0), kept: "launcher made it"},
		{name: "a clone of its own", found: Clone, s: settled(0, 0), kept: "no worktree of"},
		{name: "another clone's worktree", found: WorktreeElse, s: settled(0, 0), kept: "no worktree of"},
		{name: "outside the agents folder", w: func(w Want) Want { w.Dir = filepath.Join(home, "elsewhere", w.Agent); return w }, found: WorktreeOfMain, s: settled(0, 0), kept: "not a folder skein makes"},
		{name: "the main clone", w: func(w Want) Want { w.Dir = w.Main; return w }, found: WorktreeOfMain, s: settled(0, 0), kept: "not a folder skein makes"},
		{name: "nothing there", found: Missing, s: settled(0, 0)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := want("builder-2")
			if c.w != nil {
				w = c.w(w)
			}
			r := reads()
			r.found[w.Dir] = c.found
			l := fakelauncher.New()
			l.Caps.Workspace = c.caps.Workspace
			rt := RetireWorktree(r, l, w, c.s)
			if rt.Remove != c.remove || (c.kept == "") != (rt.Kept == "") || !strings.Contains(rt.Kept, c.kept) {
				t.Fatalf("%+v, want remove %v, kept saying %q", rt, c.remove, c.kept)
			}
			rm := &removes{}
			if err := RemoveWorktree(context.Background(), rm, rt); err != nil {
				t.Fatal(err)
			}
			if got := len(rm.asked) == 1; got != c.remove || (c.remove && rm.asked[0] != w.Main+" "+w.Dir) {
				t.Errorf("asked to remove %q, want it removed: %v", rm.asked, c.remove)
			}
		})
	}
}

// A remove git refuses comes back as git's error, so the folder is said to
// be kept with it.
//
// What it costs when this fails: a remove that did not happen reads as
// done, and the plan's line says a folder went that is still there.
func TestARemoveGitRefusesIsItsError(t *testing.T) {
	t.Parallel()
	w := want("builder-2")
	r := reads()
	r.found[w.Dir] = WorktreeOfMain
	rt := RetireWorktree(r, fakelauncher.New(), w, settled(0, 0))
	refused := errors.New("git worktree remove: contains modified or untracked files")
	if err := RemoveWorktree(context.Background(), &removes{err: refused}, rt); !errors.Is(err, refused) {
		t.Errorf("remove: %v, want git's refusal", err)
	}
}
