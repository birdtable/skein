package claude

// The two files a launch passes: the
// agent's --settings file and its --mcp-config file, in Claude's own
// shapes. skein writes both under its state folder, never in the worktree
// and never in a config home, so the worktree stays clean for the agent's
// stand-down and the home stays as Claude keeps it. And the names of the
// flags a launch passes, which its started file records (G-052).

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A SettingsSpec is what goes into an agent's --settings file: spec's, so
// the commands fill one without this package.
type SettingsSpec = spec.SettingsSpec

// SettingsFile is the package's SettingsFile: spec.SettingsWriter.
func (*Claude) SettingsFile(s SettingsSpec) ([]byte, error) { return SettingsFile(s) }

// MCPFile is the package's MCPFile: spec.MCPDefiner's half that writes.
func (*Claude) MCPFile(names []string, defs map[string]json.RawMessage) ([]byte, error) {
	return MCPFile(names, defs)
}

// ParseMCPDefs is the package's ParseMCPDefs: spec.MCPDefiner's half that
// reads.
func (*Claude) ParseMCPDefs(b []byte) (map[string]json.RawMessage, error) { return ParseMCPDefs(b) }

// SettingsFile is s as Claude's settings JSON. Claude merges the lists
// with the person's own rules, and a deny wins (settings, precedence).
// With plugins_enabled set it reads the plugins Claude knows (KnownPlugins),
// and with skills_enabled the skills of the home (HomeSkills); where either
// can't be read, the file is whole without that key and the error wraps
// spec.ErrUnread, naming why (R5).
func SettingsFile(s SettingsSpec) ([]byte, error) {
	out := map[string]any{
		"permissions": map[string]any{"allow": orEmpty(s.Allow), "deny": orEmpty(s.Deny)},
		"env":         s.Env,
	}
	if s.Env == nil {
		out["env"] = map[string]string{}
	}
	if !s.RemoteControl {
		out["disableRemoteControl"] = true
	}
	if s.StrictMCP {
		out["disableClaudeAiConnectors"] = true
	}
	if s.Inbound != "" {
		out["crossSessionInbound"] = s.Inbound
	}
	aiSkills(out, s)
	unread := errors.Join(enablePlugins(out, s), enableSkills(out, s))
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), unread
}

func orEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// MCPFile is the agent's MCP set as --mcp-config takes it: each server it
// names, from defs, which is Claude's .mcp.json mcpServers. A name defs
// does not hold is an error: a strict set missing a server is not the set
// the roster asked for.
func MCPFile(names []string, defs map[string]json.RawMessage) ([]byte, error) {
	servers := map[string]json.RawMessage{}
	var missing []string
	for _, n := range names {
		d, ok := defs[n]
		if !ok {
			missing = append(missing, n)
			continue
		}
		servers[n] = d
	}
	if len(missing) > 0 {
		have := slices.Sorted(maps.Keys(defs))
		return nil, fmt.Errorf("mcp %v: no definition in mcp.json, which defines %v", missing, have)
	}
	b, err := json.MarshalIndent(map[string]any{"mcpServers": servers}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// MaxMCPDefs is the most read of one mcp.json.
const MaxMCPDefs = 1 << 20

// ParseMCPDefs reads Claude's .mcp.json shape, {"mcpServers": {...}}, each
// server kept as written.
func ParseMCPDefs(b []byte) (map[string]json.RawMessage, error) {
	if len(b) > MaxMCPDefs {
		return nil, fmt.Errorf("%d bytes, more than %d", len(b), MaxMCPDefs)
	}
	var f struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	if f.Servers == nil {
		return nil, fmt.Errorf("no mcpServers object")
	}
	for n, d := range f.Servers {
		var obj map[string]json.RawMessage
		if json.Unmarshal(d, &obj) != nil {
			return nil, fmt.Errorf("server %q is not an object", n)
		}
	}
	return f.Servers, nil
}

// FlagNames are the names of the flags in argv, a claude command line, in
// the order they are passed, each once: the word before an = alone, and no
// value, path, id or prompt ever (R6): the word after a flag that takes
// one is its value, whatever it looks like. The program is left out, and so
// is everything after --, the prompt. --session-id, --autocompact,
// --remote-control and --effort are not documented with --bg, so skein
// passes them on Claude's say-so, and a start records the names it passed,
// so a later change in what Claude does with one can be traced to a start
// (G-052).
func FlagNames(argv []string) []string {
	var out []string
	for i := 1; i < len(argv) && argv[i] != "--"; i++ {
		name, _, inline := strings.Cut(argv[i], "=")
		if !flagName.MatchString(name) {
			continue
		}
		if !inline && slices.Contains(valued(), name) {
			i++ // its value, whatever it looks like
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// valued are the flags flags, Start and Resume pass with their value as
// the next word.
func valued() []string {
	return []string{flagSessionID, flagResume, "--model", "--effort", "--autocompact", "--permission-mode", "--add-dir", "--plugin-dir", "--mcp-config", "--settings"}
}

// The flags that name the session a start opens and a resume goes on with.
const (
	flagSessionID = "--session-id"
	flagResume    = "--resume"
)

// flagName is a flag's name as claude takes one: a dash or two, then a
// lowercase word. A value never matches, a negative number among them.
var flagName = regexp.MustCompile(`^--?[a-z][a-z0-9-]*$`)
