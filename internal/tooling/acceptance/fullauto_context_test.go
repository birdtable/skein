package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// climbOf writes the transcript of agent's last start as Claude does, one reply a minute ending
// now, each holding the context the case gives it: the reading a round makes of how full the
// agent's context stands. The case sets the numbers; nothing here is a constant of the code.
func climbOf(t *testing.T, env map[string]string, project, agent, cwd string, contexts ...int) {
	t.Helper()
	p := transcript.Path(env["CLAUDE_CONFIG_DIR"], cwd, launchedSession(t, env, project, agent))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	now := time.Now().UTC()
	for i, c := range contexts {
		at := now.Add(-time.Duration(len(contexts)-1-i) * time.Minute)
		fmt.Fprintf(&b, `{"sessionId":%q,"type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
			launchedSession(t, env, project, agent), at.Format(time.RFC3339), i, c)
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fullAutoContext is the context part of the full-auto case: an agent whose context climbs past
// its warning's share of the limit the roster gives it is told, with its lead, by the Engine's
// round, once for the climb, so no agent runs into its limit unwarned in the night.
func fullAutoContext(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	roster, _, agents := leadFleet(t, dir, env, run, "", "every = \"10s\"\n")
	// the builder kind's limit is 300k tokens, warned at the default share of it
	const limit = 300_000
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	// 60%, 75%, then 90% of the limit: past the warning
	climbOf(t, env, "tidy", "builder", filepath.Join(agents, "builder"), limit*6/10, limit*75/100, limit*9/10)
	engineOwns(t, env, roster)
	// the builder's plugin is firing: its session has a hook event, so the round has no silent hook to tell
	e := event.Event{TS: time.Now(), Project: "tidy", Agent: "builder", Session: launchedSession(t, env, "tidy", "builder"), Kind: spec.SpoolToolBefore, Src: "hook", V: event.Version}
	e.ID = event.NewID(e.TS)
	if err := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein")).PutEvent(t.Context(), e, nil); err != nil {
		t.Fatal(err)
	}
	const words = "write the queue state to the run log now, before compaction"
	deadline := time.Now().Add(2 * time.Minute)
	for !strings.Contains(enginetest.Inbox(t, env, "tidy", "lead"), words) {
		if time.Now().After(deadline) {
			t.Fatalf("builder's context climbed past its warning and its lead was never told; lead's inbox: %s\nbuilder inbox: %s\nledger: %s\nstatus:\n%s", enginetest.Inbox(t, env, "tidy", "lead"), enginetest.Inbox(t, env, "tidy", "builder"), enginetest.Ledger(t, env, "tidy"), run("status").Out())
		}
		pauseFor(t, 3*time.Second)
	}
	// the climb is one episode: three more rounds tell no one again
	pauseFor(t, 35*time.Second)
	if n := strings.Count(enginetest.Inbox(t, env, "tidy", "lead"), words); n != 1 {
		t.Errorf("the lead's inbox holds %d warnings of builder's one climb, want 1:\n%s", n, enginetest.Inbox(t, env, "tidy", "lead"))
	}
}
