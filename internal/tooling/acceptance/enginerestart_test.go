package acceptance

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The built skein-engine is stopped and started again 3 s later. With the
// mark a planned restart leaves, an agent's Bash call and its send made in
// between wait and go through, and the Engine that comes up takes the mark
// out. With no mark, or one past its limit, both are refused as for any
// stopped Engine, and neither says it restarts.
//
// What it costs when this fails: a restart of a second stops every agent
// that calls a tool in it, or an Engine stopped for good has each tool call
// wait ten seconds and be told to try again.
func TestToolCallsAndSendsOutwaitAPlannedRestart(t *testing.T) {
	t.Parallel()
	_, env, run := unkeptFleetMachine(t)
	stop := enginetest.Start(t, isolate.TempDir(t), env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	folder := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1")
	pushed(t, folder)
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	agent := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder-1", "SKEIN_ROSTER": rosterOf(t, env, "tidy"), "SKEIN_SEND_WAIT": "0", "CLAUDE_PID": ""}
	maps.Copy(agent, env)
	const ls = `{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`
	calls := func() (bash, send clitest.Result) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			bash = clitest.RunStdin(t, folder, agent, ls, "hook", "claude", "PreToolUse", "gate")
		}()
		send = clitest.RunIn(t, folder, agent, "agent", "send", "builder-1", "the review is yours", "--apply")
		<-done
		return bash, send
	}
	if bash, send := calls(); bash.Code != 0 || strings.Contains(bash.Out(), "deny") || !postedID.MatchString(send.Out()) {
		t.Fatalf("with the Engine up: the Bash call exit %d, the send exit %d:\n%s\n%s", bash.Code, send.Code, bash.Out(), send.Out())
	}
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")
	stop()
	for name, mark := range map[string]func() error{
		"no mark": func() error { return engineclient.ClearRestart(state) },
		"stale":   func() error { return engineclient.MarkRestart(state, time.Now().Add(-spec.EngineRestartMost)) },
	} {
		if err := mark(); err != nil {
			t.Fatal(err)
		}
		bash, send := calls()
		if !strings.Contains(bash.Out(), "engine_down") {
			t.Errorf("%s: the Bash call: exit %d, want it refused, engine_down:\n%s", name, bash.Code, bash.Out())
		}
		if postedID.MatchString(send.Out()) || strings.Contains(send.Out(), "engine_restarting") {
			t.Errorf("%s: the send: exit %d, want it refused and no word of a restart:\n%s", name, send.Code, send.Out())
		}
	}
	if err := engineclient.MarkRestart(state, time.Now()); err != nil {
		t.Fatal(err)
	}
	var bash, send clitest.Result
	done := make(chan struct{})
	go func() { defer close(done); bash, send = calls() }()
	time.Sleep(3 * time.Second) //nolint:forbidigo // no signal to wait on: the Engine is away this long, which is the case
	enginetest.Again(t, isolate.TempDir(t), env)
	<-done
	if bash.Code != 0 || strings.Contains(bash.Out(), "deny") {
		t.Errorf("a Bash call in the restart: exit %d, want it let through:\n%s", bash.Code, bash.Out())
	}
	if !postedID.MatchString(send.Out()) {
		t.Errorf("a send in the restart: exit %d, want it posted:\n%s", send.Code, send.Out())
	}
	if engineclient.TracesAt(state).Restarting(time.Now()) {
		t.Error("the Engine is up again and the mark is still there")
	}
}
