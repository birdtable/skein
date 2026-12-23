package root

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Bare skein at a terminal, in a fleet's folder or one inside it, opens the
// app on that fleet's Overview, not on Fleets and not on another fleet's.
//
// What it costs when this fails: a person in their fleet's folder has to find
// the fleet again before they see any of it.
func TestBareSkeinInAFleetsFolderOpensItsOverview(t *testing.T) { // serial: it changes the folder, the environment and the session's console
	t.Run("its folder", func(t *testing.T) { opensAcme(t, ".") })
	t.Run("a subfolder", func(t *testing.T) { opensAcme(t, "kinds") })
}

// opensAcme is bare skein run in sub of acme's folder.
func opensAcme(t *testing.T, sub string) {
	t.Helper()
	state, dir := isolate.TempDir(t), isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", state) // where Windows keeps it
	t.Setenv("SKEIN_AGENT", "")
	if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(dir, sub))
	d, unread := cmd.FoldersOrUnread()
	if unread != "" {
		t.Fatal(unread)
	}
	for name, at := range map[string]string{"acme": filepath.Join(dir, "skein.toml"), "tidy": filepath.Join(state, "tidy", "skein.toml")} {
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte("project = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(d, name, at, time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	useConsole(t, cmd.NewConsole(look.On(look.Terminal{Interactive: true}), look.In(strings.NewReader("")), look.Out(&out), look.Err(&out)))
	var opened *tui.Model
	was := cmd.ShowApp
	t.Cleanup(func() { cmd.ShowApp = was })
	cmd.ShowApp = func(m *tui.Model) int { opened = m; return 0 }

	r := newRoot("", "")
	r.SetOut(&out)
	r.SetArgs(nil)
	if err := r.Execute(); err != nil {
		t.Fatalf("bare skein: %v\n%s", err, out.String())
	}
	if opened == nil {
		t.Fatalf("bare skein at a terminal opened no app:\n%s", out.String())
	}
	if opened.Screen() != tui.ScreenFleet || opened.Fleet() != "acme" {
		t.Errorf("the app opened on screen %d, fleet %q, not acme's overview:\n%s", opened.Screen(), opened.Fleet(), opened.View())
	}
}
