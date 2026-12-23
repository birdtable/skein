package roster_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// machine.toml's [launcher] kind is this machine's launcher for every agent,
// over skein.toml's, a kind's and an agent's own, and each says it came from
// machine.toml. With no [launcher], or the ssh one, which hosts nothing yet,
// the roster's stand as they were.
//
// What it costs when this fails: a roster that names a launcher one machine
// has can start nothing on the others, so each keeps an edit of its own in the
// roster's clone, and the clone can't be brought up to date.
func TestTheMachinesLauncherIsOverTheRosters(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"skein.toml":            "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"superset\"\ncap = 4\n\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\nbuilder-2 = { kind = \"builder\", reports_to = \"hub\", repo = \"acme/shop\" }\nbuilder-3 = { kind = \"builder\", reports_to = \"hub\", repo = \"acme/shop\" }\n",
		"kinds/builder.toml":    "launcher = \"claude\"\n",
		"agents/builder-3.toml": "launcher = \"superset\"\n",
	}
	own := map[string]string{"hub": "superset", "builder-2": "claude", "builder-3": "superset"}
	for _, c := range []struct {
		name, machine string
		agents        map[string]string
		kind          string
		names         []string
		choice        roster.LauncherChoice
	}{
		{"a local launcher", "[launcher]\nkind = \"tmux\"\n", map[string]string{"hub": "tmux", "builder-2": "tmux", "builder-3": "tmux"}, "tmux", []string{"tmux"},
			roster.LauncherChoice{Name: "tmux", From: "machine.toml:2", Over: "superset", OverFrom: "skein.toml:3"}},
		{"none", "cap = 3\n", own, "claude", []string{"superset", "claude"},
			roster.LauncherChoice{Name: "superset", From: "skein.toml:3", Also: []string{"claude"}}},
		{"ssh", "[launcher]\nkind = \"ssh\"\nhost = \"box\"\n", own, "claude", []string{"superset", "claude"},
			roster.LauncherChoice{Name: "superset", From: "skein.toml:3", Also: []string{"claude"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := isolate.TempDir(t)
			for name, body := range files {
				writeTo(t, filepath.Join(dir, "repo", name), body)
			}
			mf := filepath.Join(dir, "config", "machine.toml")
			writeTo(t, mf, c.machine)
			tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "repo", "skein.toml"), Machine: mf, Dirs: paths.Dirs{Config: filepath.Dir(mf)}})
			if err != nil {
				t.Fatal(err)
			}
			got := tr.Launchers()
			for a, want := range c.agents {
				if got.Agents[a] != want {
					t.Errorf("%s runs on %q, want %q", a, got.Agents[a], want)
				}
			}
			if got.Kinds["builder"] != c.kind || !slices.Equal(got.Names, c.names) {
				t.Errorf("an instance of builder runs on %q, and the fleet's launchers are %v; want %q and %v", got.Kinds["builder"], got.Names, c.kind, c.names)
			}
			if ch := tr.LauncherChoice(); ch.Name != c.choice.Name || ch.From != c.choice.From || ch.Over != c.choice.Over || ch.OverFrom != c.choice.OverFrom || !slices.Equal(ch.Also, c.choice.Also) {
				t.Errorf("the choice is %+v, want %+v", ch, c.choice)
			}
			e := resolve(t, tr, "builder-3")
			from := "agents/builder-3.toml:1"
			if c.choice.Over != "" {
				from = c.choice.From
			}
			if src := e.Sources["launcher"]; len(src) != 1 || src[0].String() != from {
				t.Errorf("builder-3's launcher comes from %v, want %s", src, from)
			}
		})
	}
}

// writeTo writes body at path, making its folder.
func writeTo(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
