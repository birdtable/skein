package renamed_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/renamed"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// found is each finding in src as "line: words".
func found(path, src string) []string {
	var out []string
	for _, f := range renamed.In(path, []byte(src)) {
		out = append(out, strconv.Itoa(f.Line)+": "+f.Says())
	}
	return out
}

// Each line that types a retired name is one finding with the name that
// replaces it: in a card's code, a rule, a prompt and a setting.
//
// What it costs when this fails: a card tells an agent to run a command that
// is refused, and nobody knows until the agent is stuck on it.
func TestEachLineWithARetiredNameIsOneFinding(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, path, src, want string }{
		{"a card's span", "kinds/lead.md", "Park it:\nrun `skein park <name> --apply`, then `skein stop <name>`.\n", "2: skein park: now skein agent pause; --apply is gone: the command acts without it, and --dry-run previews; skein stop <name>: now skein agent stop <name>"},
		{"a card's fence", "a.md", "```bash\n$ skein status --others\n```\n", "2: skein status --others: now skein agent --unmanaged"},
		{"an indented block", "a.md", "Then:\n\n    skein send hub \"done\" --apply\n", "3: skein send: now skein agent send; --apply is gone: the command acts without it, and --dry-run previews"},
		{"a rule", "skein.toml", "allow = [\"Bash(git *)\", \"Bash(skein park *)\"]\n", "1: skein park: now skein agent pause"},
		{"a deny list", "k.toml", "deny = [\"Bash(skein park*)\", \"Bash(skein up*)\", \"Bash(skein up --apply)\"]\n", "1: skein park: now skein agent pause; skein up: now skein fleet start; --apply is gone: the command acts without it, and --dry-run previews"},
		{"a rule with a colon", ".claude/settings.json", "{\"permissions\":{\"allow\":[\"Bash(skein send:*)\"]}}\n", "1: skein send: now skein agent send"},
		{"a prompt", "k.toml", "x = 1\nfirst = \"Run skein projects add . and wait\"\n", "2: skein projects add: now skein fleet init"},
		{"a prompt of several lines", "k.toml", "first = \"\"\"\nRun `skein check` first.\n\"\"\"\ny = 'skein up'\n", "2: skein check: now skein fleet check|4: skein up: now skein fleet start"},
		{"a flag on one of today's commands", "a.md", "`skein agent send hub hi --project acme`\n", "1: skein --project: now --fleet"},
		{"a variable", "a.md", "Set `SKEIN_PROJECT=acme`.\n", "1: SKEIN_PROJECT: now SKEIN_FLEET"},
		{"a flag that hands the fleet over", "a.md", "`skein up --apply --watch`, `skein down`\n", "1: skein up --watch: now skein fleet start, which starts what waits or falls from then on; --apply is gone: the command acts without it, and --dry-run previews; skein down: now skein fleet stop, which stands every agent down too"},
		{"--apply on today's command", "a.md", "`skein agent stop web --apply`\n", "1: --apply is gone: the command acts without it, and --dry-run previews"},
		{"--apply with a value", "a.md", "`skein log now \"x\" --apply=true`\n", "1: --apply is gone: the command acts without it, and --dry-run previews"},
		{"--apply past words in quotes", "k.toml", "first = \"Run skein agent send hub \\\"it's done\\\" --apply\"\n", "1: --apply is gone: the command acts without it, and --dry-run previews"},
		{"a deny on --apply", "k.toml", "deny = [\"Bash(skein agent stop * --apply*)\"]\n", "1: --apply is gone: the command acts without it, and --dry-run previews"},
		{"a noun's old form", "a.md", "`skein team core --lead hub`\n", "1: skein team <team>: now skein team update <team> --lead"},
	} {
		if got := strings.Join(found(c.path, c.src), "|"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// What is no retired name's command is no finding: a sentence, a comment, a
// path, a word that only begins like one, and every command of today's.
//
// What it costs when this fails: check refuses a roster with nothing wrong in
// it, and people stop reading what it says.
func TestTodaysNamesAreNoFinding(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ path, src string }{
		{"a.md", "The skein status line says so, and skein stops it.\n"},
		{"a.md", "`skein parks`, `my-skein park`, `internal/skein park`, `skein log now \"x\"`, `skein job check -- tofu --apply`, `tofu --apply`\n"},
		{"a.md", "`skein agent send hub \"type no --apply\"`, `skein agent` and `tofu --apply`\n"},
		{"k.toml", "deny = [\"Bash(skein agent stop *)\", \"Bash(tofu --apply)\"]\n"},
		{"k.toml", "# skein park is gone\nx = 'a' # skein up\n"},
		{"k.toml", "first = \"\"\"\nThe skein status line.\n\"\"\"\n"},
		{"a.md", "`skein`, `skein team`, `skein agent`\n"},
	} {
		if got := found(c.path, c.src); len(got) != 0 {
			t.Errorf("%s %q: %v", c.path, c.src, got)
		}
	}
	for _, noun := range []string{names.Fleet, names.Team, names.Agent, names.Kind} {
		if got := found("a.md", "`skein "+noun+" "+names.List+"`, `skein "+noun+" list --json`\n"); len(got) != 0 {
			t.Errorf("skein %s list: %v", noun, got)
		}
	}
	for _, now := range names.Commands() {
		if got := found("a.md", "`skein "+now+" builder-2`\n"); len(got) != 0 && now != names.Team {
			t.Errorf("skein %s: %v", now, got)
		}
	}
}

// Every command the table retires is found where a card types it.
//
// What it costs when this fails: a name retired later is refused, and no card
// that types it is named.
func TestEveryRetiredCommandIsFound(t *testing.T) {
	t.Parallel()
	n := 0
	for _, r := range retired.All() {
		if r.Kind != retired.Command {
			continue
		}
		n++
		if got := renamed.In("a.md", []byte("`skein "+r.Old+"`\n")); len(got) != 1 {
			t.Errorf("skein %s: %v", r.Old, got)
		}
	}
	if n == 0 {
		t.Fatal("the table retires no command, so this checked nothing")
	}
}

// Files is what an agent reads and no more: a changelog beside the roster is
// left alone, and a roster with nothing beside it is only itself.
//
// What it costs when this fails: a skill's old name is never read, or a
// project's own history makes its roster red.
func TestFilesAreWhatTheAgentsRead(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	want := []string{"skein.toml", "skein.md", "kinds/lead.md", "agents/hub.toml", ".claude/skills/ship/SKILL.md", ".claude/settings.json"}
	for _, f := range append(slices.Clone(want), "CHANGELOG.md", "docs/a.md", ".claude/skills/ship/run.sh") {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("`skein park`\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := renamed.Files(filepath.Join(dir, "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		in, _ := filepath.Rel(dir, f)
		got = append(got, filepath.ToSlash(in))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if fs, err := renamed.Read(files); err != nil || len(fs) != len(want) {
		t.Errorf("%d findings, %v, want one a file", len(fs), err)
	}
}
