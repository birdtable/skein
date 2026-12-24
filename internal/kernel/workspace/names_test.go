package workspace

import (
	"path/filepath"
	"testing"
)

// TestProvideSame holds the one rule every launcher's provider answers by:
// one request, one folder and one branch, whatever seat or instance it names.
// What it costs when this fails: tmux and Superset make an agent's
// folder in different places, and a resume finds nothing.
func TestProvideSame(t *testing.T) {
	t.Parallel()
	req := Workspace{Project: "acme", Agent: "builder-2", Repo: "acme/shop"}
	got := Resolve(req, "/home/me/agents")
	if got.Dir != filepath.Join("/home/me/agents", "builder-2") || got.Branch != "skein/builder-2" {
		t.Fatalf("Resolve = %q on %q", got.Dir, got.Branch)
	}
	seated := req
	seated.Seat, seated.Instance = "box", "run-1"
	if s := Resolve(seated, "/home/me/agents"); s.Dir != got.Dir || s.Branch != got.Branch {
		t.Errorf("a seat and an instance moved the folder or branch: %q on %q", s.Dir, s.Branch)
	}
	named := Resolve(Workspace{Agent: "builder-2", Dir: "/x", Branch: "feature"}, "/home/me/agents")
	if named.Dir != "/x" || named.Branch != "feature" {
		t.Errorf("a named folder and branch were not kept: %q on %q", named.Dir, named.Branch)
	}
	if BranchOf("builder-2", "builder-2") != "skein/builder-2" || BranchOf("builder-2", "wt") != "wt" {
		t.Error("BranchOf: the roster's worktree name is the branch unless it is the agent's own")
	}
}
