package root

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
)

// Every command under `engine`, as the tree registers them, refuses an
// agent: a new one is walked with the rest.
//
// What it costs when this fails: an agent runs a second worker on a fleet,
// or serves Skein Web, or stops the Engine that holds every agent's guards.
func TestEveryEngineCommandRefusesAnAgent(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "builder")
	// Already ended, so a command that is let in serves and waits for nothing.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var lines [][]string
	var walk func(c *cobra.Command, line []string)
	walk = func(c *cobra.Command, line []string) {
		if c.Runnable() {
			lines = append(lines, line)
		}
		for _, sub := range c.Commands() {
			walk(sub, append(append([]string(nil), line...), sub.Name()))
		}
	}
	engine, _, err := newRoot("", "").Find([]string{names.Engine})
	if err != nil {
		t.Fatal(err)
	}
	walk(engine, []string{names.Engine})
	if len(lines) == 0 {
		t.Fatal("no command is registered under engine")
	}
	for _, line := range lines {
		tree := newRoot("", "")
		tree.SetArgs(line)
		tree.SetOut(new(strings.Builder))
		var code exitCode
		if err := tree.ExecuteContext(ctx); !errors.As(err, &code) || int(code) != ending.Code(ending.Refused) {
			t.Errorf("%s run by an agent ended %v, not refused", strings.Join(line, " "), err)
		}
	}
}
