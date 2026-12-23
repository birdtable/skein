package root

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	look "github.com/birdtable/go-console/ui"
	"github.com/charmbracelet/x/ansi"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// readWorld runs the app's first reading, as its program does behind the
// first frame, and hands m the world it gives.
func readWorld(m *tui.Model) {
	all, _ := m.Init()().(tea.BatchMsg) //nolint:errcheck // Init batches its commands
	for _, c := range all[1:2] {        // the terminal's ground is asked first, then the world
		m.Update(c())
	}
}

// Bare skein at a terminal prints nothing before the app, which it opens on
// its frame while the list of fleets is not answered yet: the frame says what
// is being read, and a list that fails is said with what to do.
//
// What it costs when this fails: a person who types skein looks at an old
// banner and an empty screen for as long as the Engine takes, 41 s on one Mac,
// and can't even quit.
func TestTheAppOpensBeforeTheFleetsAreRead(t *testing.T) { // serial: it changes the folder, the environment and the session's console
	state, dir := isolate.TempDir(t), isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", state) // where Windows keeps it
	t.Setenv("SKEIN_AGENT", "")
	t.Chdir(dir)
	rows := &silentRows{release: make(chan struct{})}
	t.Cleanup(spec.RegisterProjectRows(func(string) spec.ProjectRows { return rows }))
	var out strings.Builder
	useConsole(t, cmd.NewConsole(look.On(look.Terminal{Interactive: true, Unicode: true, Colour: true, Width: 96}), look.In(strings.NewReader("")), look.Out(&out), look.Err(&out)))
	if wantsBanner(newRoot("", ""), nil) {
		t.Error("bare skein draws the banner before the app")
	}
	was := cmd.ShowApp
	t.Cleanup(func() { cmd.ShowApp = was })
	opened := false
	cmd.ShowApp = func(m *tui.Model) int {
		opened = true
		if n := rows.asked.Load(); n != 0 {
			t.Errorf("the app opened after the list of fleets was asked for %d times", n)
		}
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		for _, w := range []string{"skein", "Fleets", "reading your fleets…", "quit"} {
			if !strings.Contains(m.View(), w) {
				t.Errorf("no %q on the first frame:\n%s", w, m.View())
			}
		}
		close(rows.release)
		readWorld(m)
		// the panel wraps the words, so its rim and its colours are left out
		if f := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(m.View()), "│", "")), " "); !strings.Contains(f, "Couldn't read your fleets") || !strings.Contains(f, "run skein doctor") {
			t.Errorf("a list that fails is not said with what to do:\n%s", m.View())
		}
		return 0
	}
	r := newRoot("", "")
	r.SetOut(&out)
	r.SetArgs(nil)
	if err := r.Execute(); err != nil || !opened {
		t.Fatalf("bare skein: opened the app %v, %v\n%s", opened, err, out.String())
	}
	if out.String() != "" {
		t.Errorf("printed before the app: %q", out.String())
	}
}

// silentRows is a registry that answers no list of fleets until release, and
// then with an error.
type silentRows struct {
	spec.ProjectRows
	asked   atomic.Int32
	release chan struct{}
}

func (r *silentRows) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	r.asked.Add(1)
	select {
	case <-r.release:
	case <-ctx.Done():
	}
	return nil, errors.New("the Engine gave no answer")
}

// Bare skein at a terminal, in a fleet's folder, opens the app on that
// fleet's Overview, not on Fleets and not on another fleet's.
//
// What it costs when this fails: a person in their fleet's folder has to find
// the fleet again before they see any of it.
func TestBareSkeinInAFleetsFolderOpensItsOverview(t *testing.T) { // serial: it changes the folder, the environment and the session's console
	state, dir := isolate.TempDir(t), isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", state) // where Windows keeps it
	t.Setenv("SKEIN_AGENT", "")
	t.Chdir(dir)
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
	readWorld(opened)
	if opened.Screen() != tui.ScreenFleet || opened.Fleet() != "acme" {
		t.Errorf("the app opened on screen %d, fleet %q, not acme's overview:\n%s", opened.Screen(), opened.Fleet(), opened.View())
	}
}
