package loop

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// A start that makes an agent's worktree names its repo's setup step,
// where the step runs on create, with the words the plan shows; a folder
// already there, a repo with no step and a step on change alone name none.
//
// What it costs when this fails: a fresh worktree starts with no install
// and nothing says so, or every start runs an install again.
func TestAStartThatMakesAWorktreeNamesItsSetupStep(t *testing.T) {
	t.Parallel()
	f := &formation.Formation{Repos: map[string]formation.RepoSettings{
		"acme/shop": {Setup: &formation.Setup{Run: []string{"make", "deps"}, Job: "build", When: []string{"create"}}},
		"acme/docs": {Setup: &formation.Setup{Run: []string{"make", "deps"}, Job: "build", When: []string{"change"}, Inputs: []string{"deps.lock"}}},
	}}
	made := &workspace.Workspace{Project: "acme", Agent: "builder-2", Repo: "acme/shop", Dir: "/a/builder-2"}
	s, said := setupAt(f, made)
	if s == nil || *s != (workspace.Setup{Project: "acme", Agent: "builder-2", Repo: "acme/shop", Dir: "/a/builder-2"}) ||
		!strings.Contains(said, "then runs acme/shop's setup step, make deps, beside its session under skein job build (skein warm --apply)") {
		t.Errorf("a made worktree: %+v %q", s, said)
	}
	for name, w := range map[string]*workspace.Workspace{
		"no worktree made":  nil,
		"a step on change":  {Project: "acme", Agent: "d", Repo: "acme/docs", Dir: "/a/d"},
		"a repo of no step": {Project: "acme", Agent: "o", Repo: "acme/other", Dir: "/a/o"},
	} {
		if s, said := setupAt(f, w); s != nil || said != "" {
			t.Errorf("%s: %+v %q", name, s, said)
		}
	}
}
