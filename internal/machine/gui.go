package machine

// [guards.gui], the GUI guard's rule (#3592): which calls drive this
// machine's screen, how long a person must have left the keyboard and
// pointer before one runs, and whether the guard holds or only measures.
// The table's presence turns the guard on; a machine without it holds
// nothing.

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// GUI is [guards.gui].
type GUI struct {
	// Mode is hold, the default, or measure: let every call through and
	// record the ones it would hold.
	Mode string `toml:"mode"`
	// Tools are the MCP tools that drive a screen, a name or a prefix
	// ending in *; unset is GUITools.
	Tools []string `toml:"tools"`
	// Commands are regular expressions over a shell line that sends
	// keystrokes or clicks; unset is GUICommands.
	Commands []string `toml:"commands"`
	// Idle is how long since a person last used the keyboard or pointer
	// before a call runs, like 60s; unset is GUIIdle.
	Idle string `toml:"idle"`
}

// GUIHold and GUIMeasure are [guards.gui] mode's words.
const (
	GUIHold    = "hold"
	GUIMeasure = "measure"
)

// GUITools and GUICommands are the rule where [guards.gui] leaves them
// unset: the computer-use and browser MCP servers, and AppleScript's
// keystrokes and clicks and cliclick.
func GUITools() []string { return []string{"mcp__computer-use__*", "mcp__claude-in-chrome__*"} }

// GUICommands are the shell lines a rule with no commands names.
func GUICommands() []string {
	return []string{`\bosascript\b.*\b(keystroke|key code|click)\b`, `\bcliclick\b`}
}

// GUIIdle is the idle time where [guards.gui] idle is unset: a minute.
const GUIIdle = time.Minute

// mcpPrefix is how the GUI guard's hook entry sees a tool: only an MCP tool,
// beside the shell, reaches it.
const mcpPrefix = "mcp__"

// Measure is whether g only measures.
func (g *GUI) Measure() bool { return g != nil && g.Mode == GUIMeasure }

// ToolNames are g's tools, or GUITools.
func (g *GUI) ToolNames() []string {
	if g == nil || g.Tools == nil {
		return GUITools()
	}
	return g.Tools
}

// CommandPatterns are g's commands, or GUICommands.
func (g *GUI) CommandPatterns() []string {
	if g == nil || g.Commands == nil {
		return GUICommands()
	}
	return g.Commands
}

// IdleDur is g's idle time, or GUIIdle; check refuses one that does not read.
func (g *GUI) IdleDur() time.Duration {
	if g == nil || g.Idle == "" {
		return GUIIdle
	}
	d, err := time.ParseDuration(g.Idle)
	if err != nil {
		return GUIIdle
	}
	return d
}

// check is what is wrong with g, nothing for no table.
func (g *GUI) check() []error {
	if g == nil {
		return nil
	}
	var errs []error
	if g.Mode != "" && g.Mode != GUIHold && g.Mode != GUIMeasure {
		errs = append(errs, fmt.Errorf("guards.gui.mode %q is not %s or %s", g.Mode, GUIHold, GUIMeasure))
	}
	for _, t := range g.Tools {
		if !strings.HasPrefix(t, mcpPrefix) || strings.Contains(strings.TrimSuffix(t, "*"), "*") {
			errs = append(errs, fmt.Errorf("guards.gui.tools %q is not an MCP tool's name (%s…), or one with a single * at its end", t, mcpPrefix))
		}
	}
	for _, c := range g.Commands {
		if _, err := regexp.Compile(c); err != nil {
			errs = append(errs, fmt.Errorf("guards.gui.commands %q is not a regular expression: %w", c, err))
		}
	}
	if g.Idle != "" {
		if d, err := time.ParseDuration(g.Idle); err != nil || d < 0 {
			errs = append(errs, fmt.Errorf("guards.gui.idle %q is not a time like 60s", g.Idle))
		}
	}
	return errs
}
