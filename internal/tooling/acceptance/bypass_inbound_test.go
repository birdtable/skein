package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A hub in bypassPermissions and a builder in acceptEdits that reports to it:
// plan and doctor name the hub as running with no prompts, and warn that its
// messages to the builder will be held, with the keys in [runtime.claude] in
// skein.toml and in an agent's file. cross_session_inbound there ends the
// warning. The same keys in their old place are refused by both, naming the
// block, so neither warning goes quiet over a roster skein no longer reads
// that way.
//
// What it costs when this fails: a fleet runs with no prompts and nothing says
// so, or a hub's team holds every message it is sent.
func TestBypassAndInboundWarnings(t *testing.T) {
	t.Parallel()
	dir, _, run := deprecatedMachine(t, "bypass")
	agents := filepath.Join(dir, "agents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	builder := filepath.Join(agents, "builder-1.toml")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(builder, "[runtime.claude]\npermission_mode = \"acceptEdits\"\n")

	const bypass = "hub runs in bypassPermissions: no permission prompts"
	const held = "builder-1: messages from hub will be held until a person approves"
	for _, cmd := range [][]string{{"fleet", "start", "-n"}, {"doctor"}} {
		r := run(cmd...)
		for _, want := range []string{bypass, held} {
			if !strings.Contains(r.Out(), want) {
				t.Errorf("%s: exit %d, no %q:\n%s", cmd, r.Code, want, r.Out())
			}
		}
		if strings.Contains(r.Out(), "builder-1 runs in bypassPermissions") {
			t.Errorf("%s names the builder-1, which prompts:\n%s", cmd, r.Out())
		}
	}

	write(builder, "[runtime.claude]\npermission_mode = \"acceptEdits\"\ncross_session_inbound = \"accept\"\n")
	for _, cmd := range [][]string{{"fleet", "start", "-n"}, {"doctor"}} {
		r := run(cmd...)
		if !strings.Contains(r.Out(), bypass) || strings.Contains(r.Out(), "will be held") {
			t.Errorf("%s, the builder-1 accepting: exit %d:\n%s", cmd, r.Code, r.Out())
		}
	}

	roster := filepath.Join(dir, "skein.toml")
	b, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	write(roster, strings.Replace(string(b), "[runtime.claude]", "[defaults]", 1))
	const moved = "permission_mode is now [runtime.claude] permission_mode"
	for _, cmd := range [][]string{{"fleet", "start", "-n"}, {"doctor"}} {
		if r := run(cmd...); !strings.Contains(r.Out(), moved) {
			t.Errorf("%s, the old place: exit %d, no %q:\n%s", cmd, r.Code, moved, r.Out())
		}
	}
}
