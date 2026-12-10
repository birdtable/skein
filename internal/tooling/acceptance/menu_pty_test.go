package acceptance

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Through the binary at a terminal: bare skein's menu, its first row
// answered with Enter. The menu's last frame stays on the screen above what
// the picked command prints, and it asks its question once.
//
// What it costs when this fails: every pick leaves its question on the
// screen twice ("What would you like to do?", "Which agent?", "Every
// command"), and the menu reads as drawn wrong.
func TestAPickedMenuAsksItsQuestionOnce(t *testing.T) {
	t.Parallel()
	dir, env, _ := ungrown(t)
	p := clitest.Pty(t, dir, env, 100, 50)
	if s, ok := p.WaitFor(20*time.Second, func(s string, idle time.Duration) bool {
		return strings.Contains(s, "Or name it on the command line") && idle >= 200*time.Millisecond
	}); !ok {
		t.Fatalf("the menu was not drawn, and quiet, in 20 s:\n%s", s)
	}
	if err := p.Send("\r"); err != nil {
		t.Fatal(err)
	}
	p.Wait()
	const question = "What would you like to do?"
	if s := p.Screen(); strings.Count(s, question) != 1 {
		t.Errorf("after the pick the screen asks %q %d times, want once:\n%s", question, strings.Count(s, question), s)
	}
}
