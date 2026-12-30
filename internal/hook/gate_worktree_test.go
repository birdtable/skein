package hook

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-gitrun/gitenv/gittest"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A push of a held repo's worktree is held from a session that sits in an
// allowed repo's clone, and an allowed repo's worktree goes through from a
// held one, with the clones, the worktrees and the read of their repo git's own. A
// folder that is not there is refused, naming it.
//
// What it costs when this fails: a paused repo's code lands from any session
// that names its worktree with git -C or cd.
func TestAPushOfAWorktreeIsJudgedByItsOwnRepo(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folder with t.Setenv
	// The gate's budget is what one push has to be judged in, and it refuses
	// past it. A hosted runner's git has taken all of it, which says nothing
	// of whose repo the push is in, so the budget is long here.
	kept := margin
	t.Cleanup(func() { margin = kept })
	margin = -5 * time.Minute
	x := newFixture(t, "builder-2", "paused")
	x.d.Remote, x.outgoing = gitread.Remote, []string{"main.go"}
	root := isolate.TempDir(t)
	at := func(name string) string { return filepath.Join(root, name) }
	for _, name := range []string{"hq", "shop"} {
		gittest.Init(t, at(name))
		gittest.Write(t, at(name), map[string]string{"main.go": "package main\n"})
		sha := gittest.Commit(t, at(name), "first")
		gittest.SetConfig(t, at(name), "remote.origin.url", "https://example.com/acme/"+name+".git")
		gittest.AddWorktree(t, at(name), at(name+"-wt"), sha)
	}
	push := func(cwd, line string) string {
		x.run("PreToolUse", GuardGate, bashIn(at(cwd), line))
		return denied(t, x)
	}
	for _, line := range []string{"git -C ../shop-wt push", "cd ../shop-wt && git push"} {
		if r := push("hq", line); !strings.Contains(r, "carries main.go, outside") {
			t.Errorf("%q from acme/hq's clone: %q, want it held as acme/shop's code", line, r)
		}
	}
	for _, line := range []string{"git -C ../hq-wt push", "cd ../hq-wt && git push"} {
		if r := push("shop", line); r != "" {
			t.Errorf("%q from acme/shop's clone was held: %q", line, r)
		}
	}
	if r := push("hq", "git -C ../gone push"); !strings.Contains(r, "gone") {
		t.Errorf("a push from a folder that is not there: %q, want it refused, naming it", r)
	}
}
