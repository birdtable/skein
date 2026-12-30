package acceptance

import (
	"os"
	"path/filepath"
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
