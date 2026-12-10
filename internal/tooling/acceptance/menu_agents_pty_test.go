package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A roster longer than the screen is still all there in the menu's agent
// picker: the list says how many names are out of view, and the arrow keys
// reach the last one.
//
// What it costs when this fails: with 25 agents or more, the picker shows
// the first screenful and nobody is told the rest exist, so those agents
// cannot be started, stopped or sent a note from the menu.
func TestTheMenuPicksAnyOfTwentyEightAgents(t *testing.T) {
	t.Parallel()
	const n = 28
	dir, env, _ := ungrown(t)
	var b strings.Builder
	b.WriteString("project = \"acme\"\nskein = \"v0.4.1\"\nlauncher = \"tmux\"\ncap = 28\n\n[teams.core]\nshare = 1.0\nlead = \"agent-00\"\n\n[agents]\n")
	for i := range n {
		to := ", reports_to = \"agent-00\""
		if i == 0 {
			to = ""
		}
		fmt.Fprintf(&b, "agent-%02d = { kind = \"builder\", team = \"core\"%s, repo = \"me/acme\" }\n", i, to)
	}
	if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	p := clitest.Pty(t, dir, env, 100, 40)
	quiet := func(want string) func(string, time.Duration) bool {
		return func(s string, idle time.Duration) bool {
			return strings.Contains(s, want) && idle >= 200*time.Millisecond
		}
	}
	if s, ok := p.WaitFor(20*time.Second, quiet("Or name it on the command line")); !ok {
		t.Fatalf("the menu was not drawn, and quiet, in 20 s:\n%s", s)
	}
	// "start" is the fifth row: status, plan, up, view, start.
	if err := p.Send(strings.Repeat("\x1b[B", 4) + "\r"); err != nil {
		t.Fatal(err)
	}
	first, ok := p.WaitFor(20*time.Second, quiet("more below"))
	if !ok {
		t.Fatalf("the agent picker did not say how many names are below in 20 s:\n%s", first)
	}
	if !strings.Contains(first, "agent-00") || strings.Contains(first, "agent-27") {
		t.Errorf("the first screen should open at agent-00 and not reach agent-27:\n%s", first)
	}
	if err := p.Send(strings.Repeat("\x1b[B", n-1)); err != nil {
		t.Fatal(err)
	}
	last, ok := p.WaitFor(20*time.Second, quiet("agent-27"))
	if !ok {
		t.Fatalf("the last agent was not reached with %d down keys:\n%s", n-1, last)
	}
	if !strings.Contains(last, "more above") || strings.Contains(last, "more below") {
		t.Errorf("at the last agent the picker should count names above and none below:\n%s", last)
	}
	if err := p.Send("\x03"); err != nil {
		t.Fatal(err)
	}
	p.Wait()
}
