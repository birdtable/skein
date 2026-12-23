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

const notUpSession = "0f1e2d3c-4b5a-4968-8776-655443322110"

// notUp is a machine with no Engine and a tidy fleet: its environment, the
// one builder's session has, skein's state folder, and the hook run in the
// builder's folder.
func notUp(t *testing.T) (env, agent map[string]string, state string, hook func(env map[string]string, event, stdin string) clitest.Result) {
	t.Helper()
	_, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the socket's path is held to its length
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	pushed(t, folder)
	state = filepath.Join(env["XDG_STATE_HOME"], "skein")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	agent = map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder", "CLAUDE_PID": ""} // builder's session, as skein starts it
	maps.Copy(agent, env)
	return env, agent, state, func(env map[string]string, event, stdin string) clitest.Result {
		t.Helper()
		return clitest.RunStdin(t, folder, env, stdin, "hook", "claude", event)
	}
}

// With no Engine on the machine, a stop in an agent's session passes in
// silence and keeps the turn's end in one file for the session, which the
// next stop writes over. A session skein did not start keeps none.
//
// What it costs when this fails: files pile up, one a stop, for as long as
// skein is not up.
func TestWithSkeinNotUpAStopKeepsOneFileASession(t *testing.T) {
	t.Parallel()
	env, agent, state, hook := notUp(t)
	stdin := `{"session_id":"` + notUpSession + `"}`
	stop := func(env map[string]string) {
		t.Helper()
		if r := hook(env, "Stop", stdin); r.Code != 0 || r.Out() != "" {
			t.Errorf("Stop with skein not up: exit %d, want it passed in silence:\n%s", r.Code, r.Out())
		}
	}
	before := tree(t, state)
	stop(maps.Clone(env)) // a person's own session: no skein identity
	if after := tree(t, state); !maps.Equal(before, after) {
		t.Errorf("a stop of a session skein did not start wrote under skein's state folder:\nbefore %v\nafter  %v", before, after)
	}
	want := maps.Clone(before)
	file := filepath.Join("tidy", "unsent", notUpSession+",turn-end.json")
	for n := 1; n <= 2; n++ {
		stop(agent)
		after := tree(t, state)
		want[file] = after[file]
		if after[file] == "" || !maps.Equal(want, after) {
			t.Errorf("after stop %d with skein not up, want only %s added:\nbefore %v\nafter  %v", n, file, before, after)
		}
	}
}

// With no Engine on the machine, the hook in an agent's session refuses a
// tool call, saying skein's Engine isn't running and the line a person types to start
// it, and keeps one line of that refusal under skein's state folder, its
// code engine_down, so refusals while it was down can be counted once it is
// up; a prompt and a tool's end pass in silence and write nothing (a stop
// writes one file, TestWithSkeinNotUpAStopKeepsOneFileASession's).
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
	env, agent, state, hook := notUp(t)
	const session = `"session_id":"` + notUpSession + `"`
	tool := `{` + session + `,"tool_name":"Bash","tool_input":{"command":"ls"}}`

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
