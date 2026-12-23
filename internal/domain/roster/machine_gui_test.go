package roster

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// [guards.gui] reads, and its absence holds nothing. Unset tools,
// commands and idle are the defaults; a mode, tool, pattern or time that
// does not read is refused by name, and a misspelt key gets the nearest.
//
// What it costs when this fails: a typo in machine.toml turns the GUI guard
// off without a word, or names a tool its hook entry never sees.
func TestTheGUIGuardsTableReadsAndChecks(t *testing.T) {
	t.Parallel()
	c, err := parseMachine("machine.toml", []byte("[guards]\naccount_reserve = 90\n"))
	if err != nil || c.Guards.GUI != nil {
		t.Fatalf("no table: %v, %+v", err, c.Guards.GUI)
	}
	c, err = parseMachine("machine.toml", []byte("[guards.gui]\n"))
	if err != nil || c.Guards.GUI == nil {
		t.Fatalf("an empty table is on: %v", err)
	}
	g := c.Guards.GUI
	if g.Measure() || !slices.Equal(g.ToolNames(), GUITools()) || !slices.Equal(g.CommandPatterns(), GUICommands()) || g.IdleDur() != GUIIdle {
		t.Errorf("defaults: %+v", g)
	}
	c, err = parseMachine("machine.toml", []byte("[guards.gui]\nmode = \"measure\"\ntools = [\"mcp__shot__*\"]\ncommands = [\"\\\\bxdotool\\\\b\"]\nidle = \"2m\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	g = c.Guards.GUI
	if !g.Measure() || !slices.Equal(g.ToolNames(), []string{"mcp__shot__*"}) || !slices.Equal(g.CommandPatterns(), []string{`\bxdotool\b`}) || g.IdleDur() != 2*time.Minute {
		t.Errorf("set: %+v", g)
	}
	for in, want := range map[string]string{
		"[guards.gui]\nmode = \"block\"\n":       `guards.gui.mode "block" is not hold or measure`,
		"[guards.gui]\ntools = [\"computer\"]\n": `guards.gui.tools "computer" is not an MCP tool's name`,
		"[guards.gui]\ntools = [\"mcp__*_x\"]\n": `guards.gui.tools "mcp__*_x"`,
		"[guards.gui]\ncommands = [\"(open\"]\n": `guards.gui.commands "(open" is not a regular expression`,
		"[guards.gui]\nidle = \"a minute\"\n":    `guards.gui.idle "a minute" is not a time like 60s`,
		"[guards.gui]\nidel = \"60s\"\n":         "guards.gui.idel is not a key skein knows (expected a key of [guards.gui]). Did you mean idle?",
	} {
		if _, err := parseMachine("machine.toml", []byte(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}
