package gitread

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-gitrun/gitenv"
	"github.com/birdtable/go-gitrun/gitrun"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fetch made for another session takes that session's PATH and ssh agent,
// and this process's where it names none.
//
// What it costs when this fails: git finds no ssh or credential helper the
// session has, the phase is unread, and a guard refuses what the session
// could read.
func TestAFetchTakesTheEnvironmentHandedIn(t *testing.T) {
	t.Setenv("PATH", "/own/bin")
	t.Setenv("SSH_AUTH_SOCK", "/own/agent")
	ctx := WithEnv(t.Context(), map[string]string{"PATH": "/their/bin"})
	want := []string{"GCM_INTERACTIVE=never", "PATH=/their/bin", "SSH_AUTH_SOCK=/own/agent"}
	if got := loginEnv(ctx); !slices.Equal(got, want) {
		t.Errorf("a fetch is handed %q, want %q", got, want)
	}
}

// A fleet's git reads its home, PATH and ssh agent in the environment its
// context carries, and none runs for work that carries no fleet's in a
// process of several.
//
// What it costs when this fails: a fleet's phase is fetched with another
// person's login, or refused for want of its own.
func TestAFetchTakesItsFleetsEnvironment(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "/own/agent")
	for _, fleet := range []string{"acme", "tidy"} {
		ctx := environ.With(t.Context(), "", []string{"PATH=/" + fleet + "/bin", "SSH_AUTH_SOCK=/" + fleet + "/agent"})
		want := []string{"GCM_INTERACTIVE=never", "PATH=/" + fleet + "/bin", "SSH_AUTH_SOCK=/" + fleet + "/agent"}
		if got := loginEnv(ctx); !slices.Equal(got, want) {
			t.Errorf("%s's fetch is handed %q, want %q", fleet, got, want)
		}
	}
	defer environ.MustBeCarried()()
	if _, err := gitFor(t.Context()); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("a git for no fleet: %v", err)
	}
}

// A fleet's home, under the name this system reads a home by, is what its git
// runs with, in a process of several where nothing else names one.
//
// What it costs when this fails: a fleet's git runs with another account's
// config and login, or is refused though the fleet named its home.
func TestAFleetsGitTakesTheHomeHandedIn(t *testing.T) { //nolint:paralleltest // serial: MustBeCarried holds the whole process
	defer environ.MustBeCarried()()
	ctx := WithEnv(t.Context(), map[string]string{appdirs.HomeVar: isolate.TempDir(t)})
	if _, err := gitFor(ctx); err != nil {
		t.Errorf("a git for a fleet that names its home: %v", err)
	}
	if _, err := gitFor(WithEnv(t.Context(), map[string]string{"PATH": "/their/bin"})); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("a git for a fleet that names no home: %v", err)
	}
}

// git reads the home the person's own git takes: on Windows HOME where it is
// set, and the account's folder where it is not.
//
// What it costs when this fails: skein's git runs with another configuration
// and login than the person's own git in the same shell.
func TestAReadTakesTheHomeThePersonsOwnGitTakes(t *testing.T) {
	own, account, dir := isolate.TempDir(t), isolate.TempDir(t), isolate.TempDir(t)
	gitIn(t, dir, "init", "-q")
	isolate.Home(t, own)
	t.Setenv(appdirs.HomeVar, account)
	for _, home := range []string{own, account} {
		if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[core]\n\thooksPath = "+filepath.ToSlash(home)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e, err := environ.From(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want, err := gitenv.HomeOf(e.List())
	if err != nil {
		t.Fatal(err)
	}
	g, err := gitFor(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	set, err := g.Programs(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(set, func(s gitrun.Setting) bool { return s.Value == filepath.ToSlash(want) }) {
		t.Errorf("git read %+v, want the configuration in %s", set, want)
	}
}
