package gitread

import (
	"slices"
	"testing"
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
