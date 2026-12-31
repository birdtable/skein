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
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// itemAt is the agent that works a pull request and where it works.
type itemAt struct {
	project, agent, cwd, repo string
	pr                        int
}

// spendOf writes the transcript of agent's last start as Claude does: a pull request opened for
// the work item (a pr-link line), then one reply a minute, each spending the tokens the case
// gives it. The case sets the numbers; nothing here is a constant of the code.
func spendOf(t *testing.T, env map[string]string, item itemAt, spends ...int) {
	t.Helper()
	project, agent, cwd, repo, pr := item.project, item.agent, item.cwd, item.repo, item.pr
	session := launchedSession(t, env, project, agent)
	p := transcript.Path(env["CLAUDE_CONFIG_DIR"], cwd, session)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	now := time.Now().UTC()
	at := func(i int) string { return now.Add(-time.Duration(len(spends)-i) * time.Minute).Format(time.RFC3339) }
	fmt.Fprintf(&b, `{"sessionId":%q,"type":"pr-link","timestamp":%q,"prNumber":%d,"prUrl":"https://github.com/%s/pull/%d","prRepository":%q}`+"\n", session, at(0), pr, repo, pr, repo)
	for i, s := range spends {
		fmt.Fprintf(&b, `{"sessionId":%q,"type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", session, at(i+1), i, s)
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fullAutoBudget is the budget part of the full-auto case: an agent whose spend on one open work
// item reaches the share of the roster's per_item that warns is told to its lead, by the Engine's
// round reading the agent's transcript, once for the item, so no item runs past its budget unwarned
// in the night.
func fullAutoBudget(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	roster, body, agents := leadFleet(t, dir, env, run, "", "every = \"10s\"\n")
	// each item may spend 100k tokens, warned at the default share of it
	const item = 100_000
	if err := os.WriteFile(roster, []byte(body+fmt.Sprintf("\n[budgets]\nper_item = { tokens = %d }\n", item)), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := run("agent", "start", "builder-1"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	// 40%, then 50% more of the item's budget: 90% in all, past the warning
	spendOf(t, env, itemAt{"tidy", "builder-1", filepath.Join(agents, "builder-1"), "me/tidy", 7}, item*4/10, item*5/10)
	keptByTheEngine(t, dir, env, run)
	e := event.Event{TS: time.Now(), Project: "tidy", Agent: "builder-1", Session: launchedSession(t, env, "tidy", "builder-1"), Kind: spec.SpoolToolBefore, Src: "hook", V: event.Version}
	e.ID = event.NewID(e.TS)
	if err := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein")).PutEvent(t.Context(), e, nil); err != nil {
		t.Fatal(err)
	}
	const words = "near its item budget"
	deadline := time.Now().Add(3 * time.Minute)
	for !strings.Contains(enginetest.Inbox(t, env, "tidy", "lead"), words) {
		if time.Now().After(deadline) {
			t.Fatalf("builder-1 spent 90%% of an item's budget and its lead was never told; lead's inbox: %s\nledger: %s\nstatus:\n%s", enginetest.Inbox(t, env, "tidy", "lead"), enginetest.Ledger(t, env, "tidy"), run("fleet", "show").Out())
		}
		pauseFor(t, 3*time.Second)
	}
	// the item is told once: three more rounds tell no one again
	rounds := strings.Count(enginetest.Ledger(t, env, "tidy"), "watch")
	for strings.Count(enginetest.Ledger(t, env, "tidy"), "watch") < rounds+3 {
		if time.Now().After(deadline.Add(3 * time.Minute)) {
			t.Fatalf("the Engine ran no further rounds:\n%s", enginetest.Ledger(t, env, "tidy"))
		}
		pauseFor(t, 3*time.Second)
	}
	if n := strings.Count(enginetest.Inbox(t, env, "tidy", "lead"), words); n != 1 {
		t.Errorf("the lead's inbox holds %d warnings of one item's budget, want 1:\n%s", n, enginetest.Inbox(t, env, "tidy", "lead"))
	}
}
