package tmux

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// A call to tmux that its caller cancelled says so: it is not an exit of
// tmux's own, which a list would read as no server and no sessions.
//
// What it costs when this fails: a round that was cancelled reads every
// session as gone.
func TestACancelledCallIsNoExitOfTmux(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(hangEnv, "1")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	time.AfterFunc(500*time.Millisecond, cancel)
	_, err = run(ctx, self, []string{"tmux", "list-sessions"}, nil, time.Minute, 1<<20)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled call: %v, want context.Canceled", err)
	}
}

// Only tmux's word that no server runs is an empty list; any other failure
// leaves the list unread (R5).
//
// What it costs when this fails: a tmux that could not answer reads as a
// machine with no session on it.
func TestOnlyNoServerIsAnEmptyList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for stderr, empty := range map[string]bool{
		"no server running on /tmp/tmux-501/default\n":                            true,
		"psmux: no server running on C:\\Users\\me\\.psmux (-L default)\n":        true,
		"error connecting to /tmp/tmux-501/default (No such file or directory)\n": true,
		"error connecting to /tmp/tmux-501/default (Permission denied)\n":         false,
		"": false,
	} {
		tm := &Launcher{Run: (&recorder{err: &ExitError{Status: 1, Stderr: stderr}}).run}
		hs, err := tm.List(ctx, "acme")
		if (err == nil) != empty || hs != nil {
			t.Errorf("List on %q: %v, %v", stderr, hs, err)
		}
		all, err := tm.ListAll(ctx)
		if (err == nil) != empty || all != nil {
			t.Errorf("ListAll on %q: %v, %v", stderr, all, err)
		}
	}
}
