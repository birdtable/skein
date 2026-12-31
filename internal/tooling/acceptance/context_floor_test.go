package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// #136: a project whose defaults say mcp = [] starts every agent with the
// strict switch and an empty server file, and a kind that sets chrome = true
// still starts with --chrome, which is what keeps Claude in Chrome loaded
// under the switch (measured: 24 tools with --chrome, none without).
//
// What it costs when this fails: either every agent pays about 6k tokens of
// the machine's MCP tool names, or a browser agent starts with no browser.
func TestAStrictFleetKeepsAKindsClaudeInChrome(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	strict := strings.Replace(string(b), "\n[agents]", "\n[defaults]\nmcp = []\n\n[agents]", 1)
	if strict == string(b) {
		t.Fatalf("the roster init wrote:\n%s", b)
	}
	if err := os.WriteFile(roster, []byte(strict), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "kinds"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kinds", "builder.toml"), []byte("[runtime.claude]\nchrome = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	c := calls(t, env)
	for _, want := range []string{"--chrome", "--strict-mcp-config", "--mcp-config"} {
		if !strings.Contains(c, want) {
			t.Errorf("the start does not pass %s:\n%s", want, c)
		}
	}
}
