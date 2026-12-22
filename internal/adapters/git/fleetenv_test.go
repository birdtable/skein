package git

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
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
