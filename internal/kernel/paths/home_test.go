package paths

import (
	"os"
	"path/filepath"
	"testing"
)

// A project's folders come from its home, so a roster moves between
// machines unchanged (D13): <home>/agents/<name>, an agent's own dir where
// it adopts one, and home's default under XDG_DATA_HOME, with ~ the
// person's home. The cases are formation's TestAnAgentsFolderComesFromHome,
// whose methods delegate here at the move.
//
// What it costs when this fails: an agent starts in a folder that is not
// its worktree, or a roster written on one machine points at another
// person's home on the next.
func TestAnAgentsFolderComesFromHome(t *testing.T) {
	t.Parallel()
	d := Dirs{Home: "/home/you", Data: "/home/you/.local/share/skein"}
	for _, c := range []struct{ configured, name, dir, want string }{
		{"", "hub", "", "/home/you/.local/share/skein/acme/agents/hub"},
		{"~/skein/acme", "hub", "", "/home/you/skein/acme/agents/hub"},
		{"/srv/acme/", "builder-2", "", "/srv/acme/agents/builder-2"},
		{"~/skein/acme", "old", "~/old/place", "/home/you/old/place"},
	} {
		if got, err := d.AgentDir("acme", c.configured, c.name, c.dir); err != nil || got != c.want {
			t.Errorf("home %q, %s (dir %q): %s %v, want %s", c.configured, c.name, c.dir, got, err, c.want)
		}
	}
	if got, err := d.ProjectHome("acme", ""); err != nil || got != "/home/you/.local/share/skein/acme" {
		t.Errorf("the data folder's: %s %v", got, err)
	}
	if got, err := d.ProjectHome("acme", "~/skein/acme"); err != nil || got != "/home/you/skein/acme" {
		t.Errorf("a configured home beats the data folder: %s %v", got, err)
	}
	if got, err := (Dirs{}).ProjectHome("acme", ""); err == nil {
		t.Errorf("no data folder gave a home: %s", got)
	}
	if got, err := (Dirs{}).Expand("~/x"); err == nil {
		t.Errorf("no home folder expanded ~: %s", got)
	}
}

// An add_dirs entry is where the launch's --add-dir points: ~/ is the
// person's home, an absolute path is itself, and a relative entry is under
// the project's home (D21, B-224).
//
// What it costs when this fails: the brief tells the agent it may edit
// repos/me/docs, a folder its worktree doesn't hold.
func TestAnAddDirIsUnderTheHomeOrThePersons(t *testing.T) {
	t.Parallel()
	d := Dirs{Home: "/home/you", Data: "/data/skein"}
	for entry, want := range map[string]string{
		"repos/me/docs": "/data/skein/acme/repos/me/docs",
		"~/notes":       "/home/you/notes",
		"~":             "/home/you",
		"/srv/shared/":  "/srv/shared",
	} {
		if got, err := d.AddDir("acme", "", entry); err != nil || got != want {
			t.Errorf("AddDir(%q) = %s %v, want %s", entry, got, err, want)
		}
	}
	if got, _ := d.AddDir("acme", "/srv/acme", "repos/me/docs"); got != "/srv/acme/repos/me/docs" {
		t.Errorf("under a configured home: %s", got)
	}
	if got, _ := d.Expand("~alex/x"); got != "~alex/x" {
		t.Errorf("~alex/ was read as a home: %s", got)
	}
}

// B-381. Tilde is Expand's inverse: a path under the home is ~/..., the
// home itself ~, and anything else stays as it is, cleaned. A home reached
// through a link reads as ~ by its real path too. The cases are
// formation's TestTildeIsExpandsInverse.
//
// What it costs when this fails: skein writes the person's home folder,
// and so their user name, into a roster that is pushed (R7).
func TestTildeIsExpandsInverse(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	d := Dirs{Home: home}
	for in, want := range map[string]string{
		filepath.Join(home, "git", "fleet"): "~/git/fleet",
		home + "/git//fleet/":               "~/git/fleet",
		home:                                "~",
		"/elsewhere/fleet/":                 "/elsewhere/fleet",
		home + "-not/x":                     home + "-not/x",
	} {
		if got := d.Tilde(in); got != want {
			t.Errorf("Tilde(%q) = %q, want %q", in, got, want)
		}
		if back, err := d.Expand(d.Tilde(in)); err != nil || back != filepath.Clean(in) {
			t.Errorf("Expand(Tilde(%q)) = %q %v", in, back, err)
		}
	}
	// A home behind a link: Dirs carries both its forms, as dirs.Read fills
	// them (the kernel resolves no link, #3519), and a path under its real
	// folder is ~. The real folder is the target by its real path, since the
	// temp folder may itself sit behind a link, as /tmp does on a Mac.
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if got := (Dirs{Home: link, RealHome: target}).Tilde(filepath.Join(target, "git")); got != "~/git" {
		t.Errorf("a path under the home's real folder: %q, want ~/git", got)
	}
}
