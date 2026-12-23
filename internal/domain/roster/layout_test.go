package roster_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

// A project sets its agents' Superset workspace layout once, in
// [superset] workspaces, and an agent may set its own with
// superset_workspaces, in an [[agent]] block or its [agents] line. Unset
// is clone, and an agent the roster does not name has the project's. A
// value skein can't make is refused at load, by name: worktree says why it
// is not made (#644), a typo says which layout it meant.
//
// What it costs when this fails: a fleet set to session starts in clone, so
// its Superset git cost never falls, or a typo is read as the default.
func TestALayoutIsSetForTheProjectAndOverriddenByAnAgent(t *testing.T) {
	f, err := rostertree.ParseRoster("skein.toml", []byte(base+"\n[superset]\nworkspaces = \"session\"\n"+builder+"superset_workspaces = \"clone\"\n"+
		"\n[agents]\nhub = { kind = \"orchestrator\", repo = \"acme/hq\" }\n"+
		"web = { kind = \"builder\", repo = \"acme/web\", superset_workspaces = \"clone\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	for agent, want := range map[string]string{"builder": "clone", "hub": "session", "web": "clone", "scout-1": "session"} {
		if got := f.WorkspaceLayout(agent); got != want {
			t.Errorf("%s: %q, want %q", agent, got, want)
		}
	}
	if f, err := rostertree.ParseRoster("skein.toml", []byte(base+builder)); err != nil || f.WorkspaceLayout("builder") != "clone" {
		t.Errorf("unset: %v %q, want clone", err, f.WorkspaceLayout("builder"))
	}

	for _, c := range []struct{ name, toml, want string }{
		{"project worktree", base + "\n[superset]\nworkspaces = \"worktree\"\n" + builder,
			`skein.toml:7: [superset] workspaces "worktree" is not a layout skein makes: Superset has no create at an existing folder`},
		{"project typo", base + "\n[superset]\nworkspaces = \"sesion\"\n" + builder,
			`[superset] workspaces "sesion" is not a layout skein knows: one of clone, session. Did you mean session?`},
		{"agent's own", base + builder + "superset_workspaces = \"worktree\"\n",
			`agent builder: superset_workspaces "worktree" is not a layout skein makes`},
		{"an agents line", base + builder + "\n[agents]\nhub = { kind = \"b\", repo = \"acme/x\", superset_workspaces = \"tmux\" }\n",
			`agent hub: superset_workspaces "tmux" is not a layout skein knows`},
	} {
		_, err := rostertree.ParseRoster("skein.toml", []byte(c.toml))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v\nwant %q", c.name, err, c.want)
		}
	}
}
