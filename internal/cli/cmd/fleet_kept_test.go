package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The fleet a served command opens is the tree the one before it read while
// its files stand, with launchers of its own; an edit to the roster or to a
// kind's launcher is read by the next command.
//
// What it costs when this fails: every `skein log now`, send and status the
// Engine's worker serves reads and resolves the whole roster again, the CPU
// its GC spent at 17 agents; or, kept too long, a command runs on a roster
// a person has since edited, or on a launcher one command already used.
func TestAServedCommandOpensTheTreeOnceWhileItsFilesStand(t *testing.T) { //nolint:paralleltest // serial: the fleet's launcher seam is the package's
	p := newProject(t, nowFleet(3))
	repo := filepath.Dir(p.file)
	kind := filepath.Join(repo, "kinds", "builder.toml")
	if err := os.MkdirAll(filepath.Dir(kind), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kind, []byte("launcher = \"superset\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roots := []string{repo, os.Getenv("XDG_CONFIG_HOME")}
	aged(t, roots...)
	var made []string
	swap(t, &launcherFor, func(name string, _ spec.LauncherOptions) (spec.Launcher, error) {
		made = append(made, name)
		return p.fake, nil
	})
	open := func(what string) *crew {
		t.Helper()
		made = nil
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			t.Fatalf("%s: the fleet did not open: %d", what, code)
		}
		return fl
	}

	first := open("the first command")
	second := open("the second command")
	if second.Tree != first.Tree {
		t.Error("a second command on an unchanged roster read it again")
	}
	if _, mux := second.Launcher.(*lifecycle.Mux); !mux || !slices.Equal(made, []string{"tmux", "superset"}) {
		t.Errorf("the second command's launchers: %T made %v, want a Mux of tmux and superset made for it", second.Launcher, made)
	}

	if err := os.WriteFile(kind, []byte("model = \"sonnet\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	more := "[[agent]]\nname = \"builder-3\"\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = \"builder-3\"\n"
	if err := os.WriteFile(p.file, append(was, more...), 0o600); err != nil {
		t.Fatal(err)
	}
	aged(t, roots...)
	edited := open("after the edit")
	if edited.Tree == second.Tree {
		t.Fatal("a command after the roster's edit read the tree from before it")
	}
	if _, ok := edited.Roster.Agent("builder-3"); !ok {
		t.Error("the agent the edit added is not in the roster read")
	}
	if _, mux := edited.Launcher.(*lifecycle.Mux); mux || !slices.Equal(made, []string{"tmux"}) {
		t.Errorf("after the kind's launcher went: %T made %v, want tmux alone", edited.Launcher, made)
	}
}
