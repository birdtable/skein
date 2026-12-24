package git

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

// A clone logs in with the PATH and ssh agent of the fleet it is made for,
// and none is made for work that carries no fleet's in a process of several.
//
// What it costs when this fails: a fleet's repo is cloned with another
// person's login.
func TestACloneTakesItsFleetsLogin(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "/own/agent")
	for _, fleet := range []string{"acme", "tidy"} {
		ctx := environ.With(t.Context(), "", []string{"PATH=/" + fleet + "/bin", "SSH_AUTH_SOCK=/" + fleet + "/agent"})
		want := []string{"GCM_INTERACTIVE=never", "PATH=/" + fleet + "/bin", "SSH_AUTH_SOCK=/" + fleet + "/agent"}
		if got := loginEnv(ctx); !slices.Equal(got, want) {
			t.Errorf("%s's clone is handed %q, want %q", fleet, got, want)
		}
	}
	defer environ.MustBeCarried()()
	if _, err := git(t.Context()); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("a git for no fleet: %v", err)
	}
}

// git reads the home the person's own git takes: on Windows HOME where it is
// set, and the account's folder where it is not.
//
// What it costs when this fails: skein's git runs with another configuration
// and login than the person's own git in the same shell.
func TestAWriteTakesTheHomeThePersonsOwnGitTakes(t *testing.T) {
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
	g, err := git(t.Context())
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
