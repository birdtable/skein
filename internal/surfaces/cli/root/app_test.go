package root

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/tuitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Bare skein at a terminal prints nothing before the app, which it opens on
// its frame while the list of fleets is not answered yet: the frame says what
// is being read, and a list that fails is said with what to do.
//
// What it costs when this fails: a person who types skein looks at an old
// banner and an empty screen for as long as the Engine takes, 41 s on one Mac,
// and can't even quit.
func TestTheAppOpensBeforeTheFleetsAreRead(t *testing.T) { // serial: it changes the folder, the environment and the session's console
	ownRun(t)
	state, dir := isolate.TempDir(t), isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", state) // where Windows keeps it
	t.Setenv("SKEIN_AGENT", "")
	t.Chdir(dir)
	rows := &silentRows{asking: make(chan struct{}, 1), release: make(chan struct{})}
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
		go func() {
			<-rows.asking // the list is asked for and has not answered
			close(rows.release)
		}()
		first := ""
		failed := tuitest.Until(m, 80, 24, func(f string) bool {
			if first == "" {
				first = f // before any read has answered
			}
			return strings.Contains(f, "Couldn't read your fleets")
		})
		for _, w := range []string{"skein", "Fleets", "reading your fleets…", "quit"} {
			if !strings.Contains(first, w) {
				t.Errorf("no %q on the first frame:\n%s", w, first)
			}
		}
		words := func(frame string) string { // without the panel's rim, at which they wrap
			return strings.Join(strings.Fields(strings.ReplaceAll(frame, "│", "")), " ")
		}
		if f := words(failed); !strings.Contains(f, "Couldn't read your fleets") || !strings.Contains(f, "run skein doctor") {
			t.Errorf("a list that fails is not said with what to do:\n%s", failed)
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
	asking  chan struct{} // holds one once the list is asked for
	release chan struct{}
}

func (r *silentRows) Projects(ctx context.Context) ([]spec.ProjectEntry, error) {
	r.asked.Add(1)
	select {
	case r.asking <- struct{}{}:
	default:
	}
	select {
	case <-r.release:
	case <-ctx.Done():
	}
	return nil, errors.New("the Engine gave no answer")
}

// Bare skein at a terminal, in a fleet's folder or one inside it, opens the
// app on that fleet's Overview, not on Fleets and not on another fleet's.
//
// What it costs when this fails: a person in their fleet's folder has to find
// the fleet again before they see any of it.
func TestBareSkeinInAFleetsFolderOpensItsOverview(t *testing.T) { //nolint:paralleltest // it changes the folder, the environment and the session's console
	t.Run("its folder", func(t *testing.T) { opensAcme(t, ".") })      //nolint:paralleltest // as above
	t.Run("a subfolder", func(t *testing.T) { opensAcme(t, "kinds") }) //nolint:paralleltest // as above
}

// opensAcme is bare skein run in sub of acme's folder.
func opensAcme(t *testing.T, sub string) {
	t.Helper()
	ownRun(t)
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
		if err := os.WriteFile(at, []byte("fleet = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		projectfake.Add(t, d.State, name, at)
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
	tuitest.Until(opened, 80, 24, func(string) bool { return opened.Screen() == tui.ScreenFleet })
	if opened.Screen() != tui.ScreenFleet || opened.Fleet() != "acme" {
		t.Errorf("the app opened on screen %d, fleet %q, not acme's overview:\n%s", opened.Screen(), opened.Fleet(), opened.View())
	}
}
