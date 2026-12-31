package acceptance

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An Engine stopped while the call that starts a session still runs leaves
// that session running, which is no process the Engine left behind: the
// check at the Engine's stop (enginetest) passes.
func TestAStopInTheMiddleOfAStartLeavesTheSession(t *testing.T) {
	t.Parallel()
	_, env, run := sendFleet(t, true)
	tmux := env["SKEIN_FAKE_TMUX_DIR"]
	pid := filepath.Join(tmux, "sessions", "tidy_builder-1", "pid")
	if _, err := os.Stat(pid); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the paused agent still has a session: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmux, "linger"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	posted(t, run("agent", "send", "builder-1", "the review is yours"))
	each := time.NewTicker(20 * time.Millisecond)
	defer each.Stop()
	for end := time.Now().Add(90 * time.Second); ; <-each.C {
		b, err := os.ReadFile(pid)
		if err == nil && strings.HasSuffix(string(b), "\n") {
			return // the Engine stops now, with new-session still running
		}
		if time.Now().After(end) {
			t.Fatalf("the sleeper was not woken: %v\n%s", err, calls(t, env))
		}
	}
}
