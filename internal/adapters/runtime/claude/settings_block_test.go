package claude_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/rostertree"
)

// A roster that sets cross_session_inbound in [runtime.claude], at the
// project's level and again in a kind's file, gives the committed --settings
// document: the kind's value wins, and allow and deny from each level reach
// the permissions. SKEIN_GOLDEN=write rewrites the file.
//
// What it costs when this fails: a roster moved to the block starts its
// agents with other settings than it says.
func TestSettingsFromABlockRoster(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"skein.toml": `project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[defaults]
deny = ["Bash(rm -rf:*)"]

[runtime.claude]
cross_session_inbound = "hold"

[agents]
builder = { kind = "builder", repo = "acme/shop" }
`,
		"kinds/builder.toml": `allow = ["Bash(make check)"]

[runtime.claude]
cross_session_inbound = "accept"
`,
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: filepath.Join(dir, "machine.toml")})
	if err != nil {
		t.Fatal(err)
	}
	e, err := tree.Resolve("builder")
	if err != nil {
		t.Fatal(err)
	}
	got, err := claude.SettingsFile(claude.SettingsSpec{Allow: e.Allow, Deny: e.Deny, Inbound: e.Inbound, RemoteControl: e.RemoteControl})
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "settings-block.json")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("the --settings document differs from %s:\n%s", golden, got)
	}
}
