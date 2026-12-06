//go:build machine

package tui

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/uitest"
)

func screenHas(want string) func(string, time.Duration) bool {
	return func(screen string, _ time.Duration) bool { return strings.Contains(screen, want) }
}

// Under a pty with TERM=xterm, what plain ssh gives, the app draws, takes the keyboard
// alone (no mouse event is sent) and quits on q with exit 0.
//
// What it costs when this fails: over ssh the app draws nothing, or needs a mouse or a
// terminal feature xterm lacks, or does not quit.
func TestPtyXterm(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^$") //nolint:gosec // the test binary, run again as the child
	cmd.Env = []string{helperEnv + "=1", "TERM=xterm"}
	p, err := uitest.StartPty(ctx, cmd, 80, 24, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	if s, ok := p.WaitFor(20*time.Second, screenHas("q quit")); !ok {
		t.Fatalf("the app drew no footer under TERM=xterm:\n%s", s)
	}
	if err := p.Send("q"); err != nil {
		t.Fatal(err)
	}
	if code := p.Wait(); code != 0 {
		t.Fatalf("q left the app with exit %d, want 0:\n%s", code, p.Screen())
	}
}
