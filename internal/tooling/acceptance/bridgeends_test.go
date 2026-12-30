package acceptance

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Through the binary: a line with --apply is refused, a person's and an
// agent's alike, with what to type and nothing run. The same line without it
// acts, and fleet check names a card that still writes it.
//
// What it costs when this fails: a stale card's line acts, or fails with no
// fix in the answer, and nobody finds the card that writes it.
func TestApplyIsRefusedAndTheVerbActs(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "acme", "agents", "builder-1"))
	line := []string{"agent", "start", "builder-1"}
	for _, who := range []string{"", "builder-1"} {
		as := asCaller(env, who)
		r := clitest.RunIn(t, dir, as, append(line, "--apply")...)
		if r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Stdout, "--apply is gone: the command acts without it, and --dry-run previews. Nothing ran") {
			t.Errorf("SKEIN_AGENT=%q --apply: exit %d:\n%s", who, r.Code, r.Out())
		}
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Fatalf("a refused start started a session:\n%s", c)
	}
	if r := clitest.RunIn(t, dir, asCaller(env, "builder-1"), line...); r.Code != 0 || !strings.Contains(calls(t, env), "new-session -d -s acme_builder-1") {
		t.Errorf("an agent's bare start: exit %d:\n%s", r.Code, r.Out())
	}
	card := filepath.Join(dir, "kinds", "builder.md")
	if err := os.MkdirAll(filepath.Dir(card), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(card, []byte("Tell your lead:\n`skein agent send hub \"done\" --apply`\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "check"); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "kinds/builder.md:2") || !strings.Contains(r.Out(), "--apply is gone") {
		t.Errorf("a card that writes --apply: exit %d:\n%s", r.Code, r.Out())
	}
}

// Through the binary: each command 0.6 renamed, and the forms and flags it
// dropped, is an unknown one, exit 2, naming today's where there is one, and
// help says nothing of them.
//
// What it costs when this fails: an old name acts, or a script on one is told
// its flag is wrong and not its command.
func TestTheNamesSixRetiredAreUnknown(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	for line, want := range map[string]string{
		"up --watch":               `unknown command "up" for "skein". Did you mean fleet start?`,
		"down":                     `unknown command "down" for "skein". Did you mean fleet stop?`,
		"stop --all":               `unknown command "stop" for "skein". Did you mean agent stop`,
		"park hub --json":          `unknown command "park" for "skein". Did you mean agent pause?`,
		"projects add .":           `unknown command "projects" for "skein". Did you mean fleet list?`,
		"tui --file skein.toml":    `unknown command "tui" for "skein"`,
		"team core --lead hub":     `unknown command "core" for "skein team"`,
		"agent --project acme":     "unknown flag: --project",
		"engine stop --park-first": "unknown flag: --park-first",
	} {
		if r := run(strings.Fields(line)...); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Stderr, want) || strings.Contains(r.Out(), "renamed") {
			t.Errorf("skein %s: exit %d, want 2 and %q:\n%s", line, r.Code, want, r.Out())
		}
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Errorf("an old name started a session:\n%s", c)
	}
	if r := run("--help"); r.Code != 0 || strings.Contains(r.Out(), "0.6") {
		t.Errorf("help still tells of the old names: exit %d:\n%s", r.Code, r.Out())
	}
}

// Through the binary: a skein.toml that names its fleet by project, its key
// until 0.6, is refused on its line, naming fleet, and starts nothing.
//
// What it costs when this fails: a fleet's name is read from a key no page
// tells of, or its owner is told the file has no name.
func TestTheProjectKeyIsRefused(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`(?m)^fleet\b`).ReplaceAll(b, []byte("project"))
	if bytes.Equal(old, b) {
		t.Fatalf("the roster names no fleet:\n%s", b)
	}
	if err := os.WriteFile(roster, old, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"fleet check", "agent start builder-1", "fleet start"} {
		if r := run(strings.Fields(line)...); r.Code == 0 || !strings.Contains(r.Out(), "skein.toml's project: now fleet") {
			t.Errorf("skein %s: exit %d, want a refusal naming fleet:\n%s", line, r.Code, r.Out())
		}
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Errorf("a refused roster started a session:\n%s", c)
	}
}

// Through the binary: SKEIN_PROJECT, the fleet's variable until 0.6, is
// refused for a person and an agent alike, naming SKEIN_FLEET, and starts
// nothing.
//
// What it costs when this fails: skein reads past the fleet it was given and
// acts on the folder's.
func TestTheProjectVariableIsRefused(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	for _, who := range []string{"", "hub"} {
		as := maps.Clone(env)
		as["SKEIN_PROJECT"], as["SKEIN_AGENT"] = "acme", who
		for _, line := range []string{"agent", "agent start builder-1", "fleet start"} {
			r := clitest.RunIn(t, dir, as, strings.Fields(line)...)
			if r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "SKEIN_PROJECT: now SKEIN_FLEET") {
				t.Errorf("skein %s as %q: exit %d, want 2 and SKEIN_FLEET named:\n%s", line, who, r.Code, r.Out())
			}
		}
	}
	if c := calls(t, env); strings.Contains(c, "new-session") {
		t.Errorf("a refused variable started a session:\n%s", c)
	}
}
