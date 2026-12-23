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
// agent: a new one is walked with the rest. The bare `engine` and its --json
// are skipped by name: the Engine's reading is open to an agent, and every
// command under it that changes the Engine stays a person's.
//
// What it costs when this fails: an agent runs a second worker on a fleet,
// or stops the Engine that holds every agent's guards.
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
		if len(line) == 1 || strings.Join(line, " ") == names.EngineStatus {
			continue // the Engine's reading, open to an agent: TestAnAgentReadsTheEnginesStateAndCannotRestartIt holds it
		}
		if one, _, err := newRoot("", "").Find(line); err == nil && one.Flags().Lookup(flagApply) != nil {
			line = append(line, "--apply") // a bare one is refused as unsaid first
		}
		tree := newRoot("", "")
		tree.SetArgs(line)
		tree.SetOut(new(strings.Builder))
		var code exitCode
		if err := tree.ExecuteContext(ctx); !errors.As(err, &code) || int(code) != ending.Code(ending.Refused) {
			t.Errorf("%s run by an agent ended %v, not refused", strings.Join(line, " "), err)
		}
	}
}
