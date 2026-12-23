package roster_test

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

func field(e roster.Effective, name string) string {
	for _, f := range roster.Fields(e) {
		if f.Name == name {
			return f.Value
		}
	}
	return "?"
}

// The precedence, written once as a table: the most specific level wins
// a scalar and a granted list, the strictest wins a limit, denies add up,
// and plugins accumulate, general first. Each row names the file and line
// the value has to come from.
//
// What it costs when this fails: an agent runs a model, a window or a set
// of servers nobody wrote for it, and config show says it came from
// somewhere else.
func TestPrecedence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		files map[string]string
		agent string
		key   string
		want  string
		from  string // the first source, "" for none
	}{
		{"the agent beats its kind and the project",
			map[string]string{"skein.toml": smallRoster + "[defaults]\nmodel = \"opus\"\n", "kinds/builder.toml": "model = \"sonnet\"\n", "agents/builder-2.toml": "model = \"haiku\"\n"},
			"builder-2", "model", "haiku", "agents/builder-2.toml:1"},
		{"the kind beats the project",
			map[string]string{"skein.toml": smallRoster + "[defaults]\nmodel = \"opus\"\n", "kinds/builder.toml": "model = \"sonnet\"\n"},
			"builder-3", "model", "sonnet", "kinds/builder.toml:1"},
		{"the project beats skein's default",
			map[string]string{"skein.toml": smallRoster + "[runtime.claude]\nremote_control = false\n", "kinds/builder.toml": ""},
			"builder-2", "remote_control", "false", "skein.toml:11"},
		{"skein's default where nothing is set",
			map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": ""},
			"builder-2", "remote_control", "true", "skein's default"},
		{"unset is Claude's own, and nothing is passed",
			map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": ""},
			"builder-2", "effort", "", ""},
		{"an [[agent]] block's own file is the agent level, above its role's kind file",
			map[string]string{"skein.toml": "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[[agent]]\nname = \"hub\"\nrole = \"builder\"\nrepo = \"acme/hq\"\nworktree = \"hub\"\n", "kinds/builder.toml": "model = \"sonnet\"\n", "agents/hub.toml": "model = \"opus\"\n"},
			"hub", "model", "opus", "agents/hub.toml:1"},
		{"a machine ceiling holds an agent's context down",
			map[string]string{"machine.toml": "[defaults]\ncontext_max = 400_000\n", "skein.toml": smallRoster, "kinds/builder.toml": "", "agents/builder-2.toml": "context = 500_000\n"},
			"builder-2", "context", "400,000", "machine.toml:2"},
		{"the strictest ceiling wins, whatever its level",
			map[string]string{"machine.toml": "[defaults]\ncontext_max = 600_000\n", "skein.toml": smallRoster, "kinds/builder.toml": "context_max = 300_000\n", "agents/builder-2.toml": "context_max = 500_000\n"},
			"builder-2", "context_max", "300,000", "kinds/builder.toml:1"},
		{"a context under its ceiling is left as asked",
			map[string]string{"machine.toml": "[defaults]\ncontext_max = 400_000\n", "skein.toml": smallRoster, "kinds/builder.toml": "context = 200_000\n"},
			"builder-2", "context", "200,000", "kinds/builder.toml:1"},
		{"the machine's cap is stricter than the project's",
			map[string]string{"machine.toml": "cap = 2\n", "skein.toml": smallRoster, "kinds/builder.toml": ""},
			"hub", "cap", "2", "machine.toml:1"},
		{"the fleet's cap is stricter than the machine's",
			map[string]string{"machine.toml": "cap = 9\n", "skein.toml": smallRoster, "kinds/builder.toml": ""},
			"hub", "cap", "4", "skein.toml:4"},
		{"a granted list is replaced whole, never joined",
			map[string]string{"skein.toml": smallRoster + "[defaults]\nmcp = [\"github\", \"notes\"]\n", "kinds/builder.toml": "mcp = [\"browser\"]\n"},
			"builder-2", "mcp", "browser", "kinds/builder.toml:1"},
		{"an empty granted list is none, not unset",
			map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": "mcp = [\"browser\"]\n", "agents/builder-2.toml": "mcp = []\n"},
			"builder-2", "mcp", "(none)", "agents/builder-2.toml:1"},
		{"no granted list anywhere is Claude's own servers",
			map[string]string{"skein.toml": smallRoster, "kinds/builder.toml": ""},
			"builder-2", "mcp", "(Claude's own)", ""},
		{"allow rules are replaced whole as well",
			map[string]string{"skein.toml": smallRoster + "[defaults]\nallow = [\"Read\"]\n", "kinds/builder.toml": "allow = [\"Bash(npm test*)\"]\n"},
			"builder-2", "allow", "Bash(npm test*)", "kinds/builder.toml:1"},
		{"denies add up across every level",
			map[string]string{"machine.toml": "[defaults]\nmcp_deny = [\"notes\"]\n", "skein.toml": smallRoster + "[defaults]\nmcp_deny = [\"chat\"]\n", "kinds/builder.toml": "mcp_deny = [\"browser\"]\n"},
			"builder-2", "mcp_deny", "browser, chat, notes", "machine.toml:2"},
		{"a deny beats an allow: the server is taken out",
			map[string]string{"machine.toml": "[defaults]\nmcp_deny = [\"notes\"]\n", "skein.toml": smallRoster, "kinds/builder.toml": "mcp = [\"github\", \"notes\"]\n"},
			"builder-2", "mcp", "github", "kinds/builder.toml:1"},
		{"deny rules add up",
			map[string]string{"machine.toml": "[defaults]\ndeny = [\"Bash(rm -rf *)\"]\n", "skein.toml": smallRoster, "kinds/builder.toml": "", "agents/builder-2.toml": "deny = [\"Bash(curl *)\"]\n"},
			"builder-2", "deny", "Bash(curl *), Bash(rm -rf *)", "machine.toml:2"},
		{"plugins accumulate, general first, each once",
			map[string]string{"skein.toml": smallRoster + "[runtime.claude]\nplugins = [\"p/a\"]\n", "kinds/builder.toml": "[runtime.claude]\nplugins = [\"p/b\"]\n", "agents/builder-2.toml": "[runtime.claude]\nplugins = [\"p/a\", \"p/c\"]\n"},
			"builder-2", "plugins", "p/a, p/b, p/c", "skein.toml:11"},
		{"an instance of a kind takes the kind and the levels above it",
			map[string]string{"skein.toml": smallRoster + "[defaults]\neffort = \"low\"\n", "kinds/builder.toml": "", "kinds/scout.toml": "max = 2\nmodel = \"haiku\"\n"},
			"scout", "model", "haiku", "kinds/scout.toml:2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if _, ok := c.files["kinds/orchestrator.toml"]; !ok {
				c.files["kinds/orchestrator.md"] = "the hub\n"
			}
			e := resolve(t, mustTree(t, c.files), c.agent)
			if got := field(e, c.key); got != c.want {
				t.Errorf("%s = %q, want %q", c.key, got, c.want)
			}
			src := e.Sources[c.key]
			if c.key == "mcp" && c.want == "(Claude's own)" {
				src = nil
			}
			switch {
			case c.from == "" && len(src) > 0:
				t.Errorf("%s came from %v, and nothing set it", c.key, src)
			case c.from != "" && (len(src) == 0 || src[0].String() != c.from):
				t.Errorf("%s came from %v, want %s", c.key, src, c.from)
			}
		})
	}
}

// A context held under its ceiling says so, naming both files, and check
// warns at the line that asked for more.
func TestACeilingSaysWhatItHeldDown(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{"machine.toml": "[defaults]\ncontext_max = 400_000\n", "skein.toml": smallRoster,
		"kinds/builder.toml": "", "kinds/orchestrator.md": "x\n", "agents/builder-2.toml": "context = 500_000\n"})
	e := resolve(t, tr, "builder-2")
	if len(e.Notes) != 1 || !strings.Contains(e.Notes[0], "context 500,000 from agents/builder-2.toml:1 is above context_max 400,000 from machine.toml:2") {
		t.Errorf("notes: %q", e.Notes)
	}
	if !hasWarning(tr, "agents/builder-2.toml:1: context 500,000") {
		t.Errorf("warnings: %v", tr.Warnings())
	}
}

func hasWarning(tr *roster.Tree, want string) bool {
	for _, w := range tr.Warnings() {
		if strings.Contains(w.String(), want) {
			return true
		}
	}
	return false
}

// A project whose skein.toml tells no person says so in each agent's
// notes, which config show prints.
//
// What it costs when this fails: no notice reaches a person and nothing
// an agent's config shows says it is meant.
func TestOperatorNoneIsANote(t *testing.T) {
	t.Parallel()
	tr := mustTree(t, map[string]string{"skein.toml": smallRoster + "\n[notify]\noperator = \"none\"\n", "kinds/builder.toml": "", "kinds/orchestrator.md": "x\n"})
	if e := resolve(t, tr, "builder-2"); !strings.Contains(strings.Join(e.Notes, "\n"), "notices to a person: none, by skein.toml") {
		t.Errorf("notes: %q", e.Notes)
	}
}
