package layout

import (
	"strings"
	"testing"
)

// An agent's layout is its own, else the project's, else clone, and
// a value skein.toml may hold is refused by name unless the launcher can
// make it: worktree, ruled out, is refused saying why (#644).
//
// What it costs when this fails: a typo in skein.toml is read as clone, or
// a project set to worktree is refused with no reason, or starts its
// agents in a layout nobody built.
func TestALayoutIsTheAgentsThenTheProjectsThenClone(t *testing.T) {
	for _, c := range []struct{ agent, project, want string }{
		{"", "", Clone},
		{"", Session, Session},
		{Clone, Session, Clone},
		{Session, "", Session},
	} {
		if got := Of(c.agent, c.project); got != c.want {
			t.Errorf("Of(%q, %q) = %q, want %q", c.agent, c.project, got, c.want)
		}
	}
	for _, v := range append([]string{""}, Built()...) {
		if why := Check(ProjectKey, v); why != "" {
			t.Errorf("%q refused: %s", v, why)
		}
	}
	want := `[superset] workspaces "worktree" is not a layout skein makes: Superset has no create at an existing folder, and archiving a worktree workspace removes its folder with any uncommitted work (R3). Use one of clone, session`
	if why := Check(ProjectKey, "worktree"); why != want {
		t.Errorf("worktree: %q\nwant %q", why, want)
	}
	if why := Check(AgentKey, "clonr"); !strings.Contains(why, `superset_workspaces "clonr" is not a layout skein knows: one of `+strings.Join(Built(), ", ")+`. Did you mean clone?`) {
		t.Errorf("a typo: %q", why)
	}
	if why := Check(AgentKey, "tmux"); !strings.Contains(why, `"tmux" is not a layout`) || strings.Contains(why, "Did you mean") {
		t.Errorf("a stranger: %q", why)
	}
}
