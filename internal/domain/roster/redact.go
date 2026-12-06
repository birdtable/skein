package roster

// [rules.redact]: what the project has cleared from a tool's output
// before the agent reads it. tools are the tools whose output is cleared,
// patterns the project's own regular expressions beside skein's, each with
// a name, and notify_lead whether the lead is told when one clears
// something. It is the project's alone, and its patterns are compiled once,
// at check: a pattern that does not compile, or that matches the empty
// string and so would clear between every character, is refused, as is a
// tool no runtime has. check reads the key, and the PostToolUse hook
// clears output by it (G-529).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// RedactKey is the key's dotted name.
const RedactKey = "rules.redact"

// mcpPrefix starts the name of every MCP tool, which no runtime can list
// before its servers run: a name with it, or a glob of it, is taken.
const mcpPrefix = "mcp__"

// A RedactPattern is one of the project's patterns, as written: its name,
// its expression and where it is.
type RedactPattern struct {
	Name, Expr, File string
	Line             int
}

// A Redact is [rules.redact] as written, or its default.
type Redact struct {
	Tools      []string
	Patterns   []RedactPattern
	NotifyLead bool
	File       string
	Line       int
}

// DefaultRedact is [rules.redact] where the project leaves it out: Bash,
// Read and Grep cleared, no pattern of the project's own, and the lead
// told.
func DefaultRedact() Redact {
	return Redact{Tools: []string{"Bash", "Read", "Grep"}, NotifyLead: true}
}

// A RedactFinding is what check refuses in [rules.redact], at its line.
type RedactFinding struct {
	Key, File string
	Line      int
	Text      string
}

func (f RedactFinding) String() string { return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.Text) }

// A CompiledPattern is a pattern check took, compiled once.
type CompiledPattern struct {
	Name string
	Re   *regexp.Regexp
}

// CompileRedact is r's patterns compiled, in order, and what check refuses
// in r: a tool that is not one of known, the tools the project's runtimes
// have, nor an MCP tool; a pattern with no name or a name another took; a
// pattern that does not compile; and one that matches the empty string. A
// refused pattern is not compiled in.
func CompileRedact(r Redact, known []string) ([]CompiledPattern, []RedactFinding) {
	var finds []RedactFinding
	refuse := func(key, file string, line int, text string) {
		finds = append(finds, RedactFinding{Key: RedactKey + "." + key, File: file, Line: line, Text: text})
	}
	for _, tool := range r.Tools {
		if !strings.HasPrefix(tool, mcpPrefix) && !slices.Contains(known, tool) {
			refuse("tools", r.File, r.Line, fmt.Sprintf("%s.tools names %q, a tool no runtime of the project has; its tools are %s, and MCP tools start %s", RedactKey, tool, strings.Join(known, ", "), mcpPrefix))
		}
	}
	var out []CompiledPattern
	named := map[string]bool{}
	for i, p := range r.Patterns {
		show := fmt.Sprintf("%s.patterns pattern %d", RedactKey, i+1)
		if p.Name != "" {
			show = fmt.Sprintf("%s.patterns %s", RedactKey, p.Name)
		}
		re, err := regexp.Compile(p.Expr)
		switch {
		case p.Name == "":
			refuse("patterns", p.File, p.Line, show+" has no name, which a clearing is recorded under")
		case named[p.Name]:
			refuse("patterns", p.File, p.Line, show+" is a name an earlier pattern took; give each its own")
		case err != nil:
			refuse("patterns", p.File, p.Line, fmt.Sprintf("%s does not compile: %v", show, err))
		case re.MatchString(""):
			refuse("patterns", p.File, p.Line, fmt.Sprintf("%s, %q, matches the empty string, so it would clear between every character", show, p.Expr))
		default:
			out = append(out, CompiledPattern{Name: p.Name, Re: re})
		}
		named[p.Name] = true
	}
	return out, finds
}

// The class and the level the proposed rows share.
const (
	classOverride = "override"
	levelProject  = "project"
)

// A KeyRow is a key of the roster's table as its golden prints it. Default
// is what holds where no file sets it, and Proposed marks a key check
// reads that nothing acts on.
type KeyRow struct {
	Name, Class, Type, Levels, Default string
	Proposed                           bool
}

// ProposedKeys are the keys the roster has beyond internal/config's table,
// each marked proposed, in the order they were added.
func ProposedKeys() []KeyRow {
	return []KeyRow{{
		Name: RedactKey, Class: classOverride, Type: "table", Levels: levelProject,
		Default: `tools = ["Bash", "Read", "Grep"], notify_lead = true`, Proposed: true,
	}, approvalsRow(), skillsRow()}
}
