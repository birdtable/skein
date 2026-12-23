package acceptance

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
)

// fullAutoStall is the stall part of the full-auto case. An agent idle at its prompt for
// machine.toml's quiet_after while its folder holds work no commit has is named to its lead
// by the Engine's round; and an on-demand agent that went down by itself holding such work is
// started again by the next round, past skein.toml's restart_after. Either way no person finds
// a stalled agent in the morning.
func fullAutoStall(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	enginetest.Start(t, dir, env)
	roster, body, agents := leadFleet(t, dir, env, run, `helper  = { kind = "builder", start = "on-demand", repo = "me/tidy" }`,
		"every = \"10s\"\nrestart_after = \"1s\"\n")
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	if err := os.WriteFile(mt, []byte(readFile(mt)+"\n[notify]\nquiet_after = \"1s\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := machine.ParseConfig(mt, []byte(readFile(mt)))
	if err != nil {
		t.Fatal(err)
	}
	quiet := m.Notify.QuietDuration()
	for _, a := range []string{"builder", "helper"} {
		if r := run("agent", "start", a, "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
			t.Fatalf("start %s: exit %d:\n%s", a, r.Code, r.Out())
		}
		hadATurn(t, env, "tidy", a, filepath.Join(agents, a))
		// work no commit has
		writeFile(t, filepath.Join(agents, a, "half-done.go"), "package half\n")
	}

	// helper goes down by itself, its work in its folder: the next round starts it again
	downByItself(t, env, "helper", filepath.Join(agents, "helper"))
	f, err := formation.Parse(roster, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	_, after := f.SweepRestart()
	pauseFor(t, after+time.Second) // a start younger than restart_after is not made again, so one that ends as it starts is not started every round
	if r := upApplied(t, run); r.Code != 0 || !strings.Contains(r.Out(), "resumed helper: on-demand, down with live work") {
		t.Fatalf("helper went down holding work, and up did not start it again: exit %d:\n%s", r.Code, r.Out())
	}

	// builder sat idle at its prompt since an hour ago, past quiet_after: its lead is told
	// (Claude's session record holds when its status last changed; its list does not)
	idle := time.Now().Add(-time.Hour).UnixMilli()
	editList(t, env, func(e map[string]any) bool {
		if e["cwd"] == filepath.Join(agents, "builder") {
			rec := map[string]any{"statusUpdatedAt": idle}
			maps.Copy(rec, e)
			b, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(env["CLAUDE_CONFIG_DIR"], "sessions", fmt.Sprintf("%v.json", e["pid"])), string(b))
		}
		return true
	})
	keptByTheEngine(t, dir, env, run)
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if noticesWhere(t, engine, quiet+2*time.Minute, func(n spec.Notice) bool {
		return n.Agent == "builder" && n.To == "lead" && strings.Contains(n.Ask, "quiet on live work")
	}) == 0 {
		rows, _ := engine.OpenNotices(t.Context(), "tidy")
		t.Fatalf("builder sat idle on work no commit has past quiet_after, and its lead was never told; open notices: %+v\nlead's inbox: %v\nstatus:\n%s",
			rows, enginetest.Inbox(t, env, "tidy", "lead"), run("fleet", "show").Out())
	}
	// the builder stays idle through three more rounds: it is one episode, so the lead is told
	// once, in its inbox and in the open notices, and never again while it lasts
	pauseFor(t, 35*time.Second)
	told := func(n spec.Notice) bool {
		return n.Agent == "builder" && n.To == "lead" && strings.Contains(n.Ask, "quiet on live work")
	}
	if got := noticesWhere(t, engine, time.Second, told); got != 1 {
		t.Errorf("builder's one idle episode holds %d open notices to its lead after three more rounds, want 1", got)
	}
	if notes := strings.Count(enginetest.Inbox(t, env, "tidy", "lead"), "quiet on live work"); notes != 1 {
		t.Errorf("the lead's inbox holds %d notes about builder's one idle episode, want 1:\n%s", notes, enginetest.Inbox(t, env, "tidy", "lead"))
	}
}
