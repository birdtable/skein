package gitread

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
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
