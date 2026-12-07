package prune

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
)

// acmeRoster is a roster of one agent, builder, and a kind, scout.
const acmeRoster = `project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 2

[[agent]]
name     = "builder"
role     = "builder"
repo     = "acme/shop"
worktree = "builder"

[[kind]]
name = "scout"
max  = 2
ttl  = "45m"
`

// made makes each folder under root.
func made(t *testing.T, root string, rel ...string) {
	t.Helper()
	for _, r := range rel {
		if err := os.MkdirAll(filepath.Join(root, r), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// Every folder skein made is listed with the roster that owns it: a
// registered project's folders in its state and its home, each agent's,
// an instance of a declared kind's among them. An agent's folder the roster
// does not name is an orphan, and so is a home folder of agents no project
// skein knows owns, each with why; the machine scope's folder is skein's own
// and no project's (G-526, #2504).
//
// What it costs when this fails: a folder is cleaned up as nobody's while a
// roster still names it, or an orphan is kept forever, because nothing said
// whose it was.
func TestEveryFolderIsListedWithTheRosterThatOwnsIt(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir(), Data: t.TempDir()}
	file := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(file, []byte(acmeRoster), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(d, "acme", file, time.Now()); err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r // as the registry holds it, its links followed (registry.Register): a Mac's /tmp reads as /private/tmp
	}
	made(t, d.State, "acme/agents/builder", "acme/agents/scout-1a2b", "acme/agents/old-one", "_machine/events")
	made(t, d.Data, "acme/agents/builder", "ghost/agents/x", "plugins/claude")
	got, unread := Folders(registered{}, d)
	if len(unread) != 0 {
		t.Fatalf("not read: %v", unread)
	}
	var lines []string
	for _, f := range got {
		rel, _ := filepath.Rel(map[string]string{InState: d.State, InHome: d.Data}[f.Where], f.Path)
		line := f.Where + " " + rel + " " + f.Project + "/" + f.Agent
		if f.Roster == file {
			line += " owned"
		}
		if f.Orphan {
			line += " orphan: " + f.Why
		}
		lines = append(lines, line)
	}
	want := []string{
		"state acme acme/ owned",
		"state acme/agents/builder acme/builder owned",
		"state acme/agents/old-one acme/old-one owned orphan: the roster at " + file + " names no agent old-one",
		"state acme/agents/scout-1a2b acme/scout-1a2b owned",
		"home acme acme/ owned",
		"home acme/agents/builder acme/builder owned",
		"home ghost ghost/ orphan: no project skein knows is named ghost",
		"home ghost/agents/x ghost/x orphan: no project skein knows is named ghost",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("the folders:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// A roster that could not be read leaves its agents' folders listed with
// no verdict, and says what was not read (R5): never all orphans.
//
// What it costs when this fails: a roster with a typo makes every one of
// its agents' folders read as nobody's, the first thing a cleanup removes.
func TestAnUnreadRosterJudgesNoFolder(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir(), Data: t.TempDir()}
	file := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(file, []byte("project = "), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(d, "acme", file, time.Now()); err != nil {
		t.Fatal(err)
	}
	made(t, d.State, "acme/agents/builder")
	got, unread := Folders(registered{}, d)
	for _, f := range got {
		if f.Orphan {
			t.Errorf("%s is an orphan of a roster not read", f.Path)
		}
	}
	if len(got) != 2 || len(unread) != 1 || !strings.Contains(unread[0], "acme's roster") {
		t.Errorf("the folders %+v, not read %v", got, unread)
	}
}
