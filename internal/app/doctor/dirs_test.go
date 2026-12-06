package doctor

import (
	"strings"
	"testing"
)

// doctor's lines for the folders say each project's own with the roster
// that owns it and how many agents' folders it holds, and each orphan with
// why; an orphaned project's agents' folders are counted on its line, not
// said again (#2504).
//
// What it costs when this fails: the owner is not said, so nobody can tell
// before a cleanup whose a folder is, or one orphaned project prints a line
// per agent.
func TestDoctorSaysEachFoldersOwnerAndMarksOrphans(t *testing.T) {
	t.Parallel()
	folders := []Folder{
		{Path: "/s/acme", Where: "state", Project: "acme", Roster: "/r/skein.toml"},
		{Path: "/s/acme/agents/builder", Where: "state", Project: "acme", Agent: "builder", Roster: "/r/skein.toml"},
		{Path: "/s/acme/agents/old", Where: "state", Project: "acme", Agent: "old", Roster: "/r/skein.toml", Orphan: true, Why: "the roster at /r/skein.toml names no agent old"},
		{Path: "/d/ghost", Where: "home", Project: "ghost", Orphan: true, Why: "no project skein knows is named ghost"},
		{Path: "/d/ghost/agents/x", Where: "home", Project: "ghost", Agent: "x", Orphan: true, Why: "no project skein knows is named ghost"},
		{Path: "/d/ghost/agents/y", Where: "home", Project: "ghost", Agent: "y", Orphan: true, Why: "no project skein knows is named ghost"},
	}
	owned, orphans := DirLines(folders)
	if want := "acme state /s/acme, 2 agents' folders, owned by /r/skein.toml"; strings.Join(owned, "\n") != want {
		t.Errorf("owned:\n%s\nwant %s", strings.Join(owned, "\n"), want)
	}
	want := []string{
		"/s/acme/agents/old (acme's state): the roster at /r/skein.toml names no agent old",
		"/d/ghost (ghost's home, with 2 agents' folders): no project skein knows is named ghost",
	}
	if strings.Join(orphans, "\n") != strings.Join(want, "\n") {
		t.Errorf("orphans:\n%s\nwant:\n%s", strings.Join(orphans, "\n"), strings.Join(want, "\n"))
	}
}
