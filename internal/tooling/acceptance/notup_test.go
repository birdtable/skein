package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// With no Engine on the machine, the hook in an agent's session refuses a
// tool call, saying skein's Engine isn't running and the line a person types to start
// it, and keeps one line of that refusal under skein's state folder, its
// code engine_down, so refusals while it was down can be counted once it is
// up; a prompt, a stop and a tool's end pass in silence and write nothing.
// A session skein did not start is let be in
// silence, with something at the Engine's socket or not, and is never put
// to it.
//
// What it costs when this fails: a tool runs with no guard asked, a person
// is kept from typing to their agent or the agent from ending its turn,
// events pile up to be sent later, a refusal goes uncounted, or a person's
// own session is refused.
func TestWithSkeinNotUpAToolCallIsRefusedAndNothingIsWritten(t *testing.T) {
	t.Parallel()
	_, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's path is held to its length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	pushed(t, folder)
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	agent := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder", "CLAUDE_PID": ""} // builder's session, as skein starts it
	maps.Copy(agent, env)
	const session = `"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110"`
	tool := `{` + session + `,"tool_name":"Bash","tool_input":{"command":"ls"}}`
	hook := func(env map[string]string, event, stdin string) clitest.Result {
		t.Helper()
		return clitest.RunStdin(t, folder, env, stdin, "hook", "claude", event)
	}

	before := tree(t, state)
	r := hook(agent, "PreToolUse", tool)
	if said := r.Out(); !strings.Contains(said, "skein's Engine isn't running") || !strings.Contains(said, "skein engine start") || !strings.Contains(said, "reason: engine_down · retry: no") || (r.Code != 2 && !strings.Contains(said, `"deny"`)) {
		t.Errorf("a tool call with skein not up: exit %d, want it refused naming skein engine start:\n%s", r.Code, said)
	}
	refusal := tree(t, state)
	var kept []string
	for p := range refusal {
		if _, ok := before[p]; !ok {
			kept = append(kept, p)
		}
	}
	if b, err := os.ReadFile(filepath.Join(state, strings.Join(kept, ""))); len(kept) != 1 || err != nil || !strings.Contains(string(b), `"reason_code":"engine_down"`) {
		t.Errorf("a refused tool call kept %v (%v), want one line, its code engine_down:\n%s", kept, err, b)
	}
	before = refusal
	for event, stdin := range map[string]string{
		"UserPromptSubmit": `{` + session + `,"prompt":"hello"}`,
		"Stop":             `{` + session + `}`,
		"PostToolUse":      tool,
	} {
		if r := hook(agent, event, stdin); r.Code != 0 || r.Out() != "" {
			t.Errorf("%s with skein not up: exit %d, want it passed in silence:\n%s", event, r.Code, r.Out())
		}
	}
	if after := tree(t, state); !maps.Equal(before, after) {
		t.Errorf("the hook wrote under skein's state folder with skein not up:\nbefore %v\nafter  %v", before, after)
	}

	foreign := maps.Clone(env) // a person's own session: no skein identity
	if r := hook(foreign, "PreToolUse", tool); r.Code != 0 || r.Out() != "" {
		t.Errorf("a session skein did not start, no Engine: exit %d, want silence:\n%s", r.Code, r.Out())
	}
	n := asked(t, state)
	if r := hook(foreign, "PreToolUse", tool); r.Code != 0 || r.Out() != "" || n.Load() != 0 {
		t.Errorf("a session skein did not start, something at the socket: exit %d, %d asks, want silence and none:\n%s", r.Code, n.Load(), r.Out())
	}
}
