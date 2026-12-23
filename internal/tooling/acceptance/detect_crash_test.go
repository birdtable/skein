package acceptance

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// Through the binary against the fake tmux: an on-demand builder whose pane
// is dead and whose last start is from before the machine booted crashed with
// its host, so up restarts it and does not leave it asleep.
//
// What it costs when this fails: after a reboot every on-demand agent the
// crash killed is put to sleep with its work half done.
func TestADeadPaneAfterAHostRebootIsARestartNotASleep(t *testing.T) {
	t.Parallel()
	unreadBootReadsNoCrash(t)
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	writeFile(t, filepath.Join(dir, "skein.toml"), `project = "tidy"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/tidy", start = "on-demand" }

[sweep]
restart = false
`)
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder")
	pushed(t, wt)
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	downByItself(t, env, "builder", wt)

	// the machine cannot be rebooted, so the last start is put before its boot
	book := &ledger.Engine{
		Records: func(state string) spec.LedgerRecorder { return engineclient.AtSocket(state) },
		Machine: event.LocalMachine,
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := book.Add(ctx, paths.Dirs{State: stateOf(env)}, ledger.Line{
		Schema: ledger.Schema, At: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		Project: "tidy", Agent: "builder", Action: ledger.Started, Reason: "declared, not running",
	}); err != nil {
		t.Fatal(err)
	}
	if r := run("fleet", "start", "-n"); !strings.Contains(r.Out(), "a crash, not an exit") {
		t.Fatalf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "a crash, not an exit") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
}

// unreadBootReadsNoCrash is the half the binary cannot be driven to: nothing
// outside it makes its boot time unreadable, so the detector is handed an
// unread one and the plan is made from what it says.
func unreadBootReadsNoCrash(t *testing.T) {
	t.Helper()
	w := plan.World{
		Project:  "tidy",
		Agents:   []plan.Agent{{Name: "builder", Kind: "builder", OnDemand: true}},
		Observed: map[string]plan.Observed{"builder": {Dead: true, Session: "s1", RanAt: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), EndSeen: spec.No}},
	}
	observe.Crash(&w, observe.Crashes{Boot: func() (*time.Time, []string) { return nil, []string{"boot time: not read"} }})
	p := plan.Make(t.Context(), w, new(guard.Registry), time.Now())
	if len(p.Actions) != 1 || p.Actions[0].Do != plan.Sleep || strings.Contains(p.Actions[0].Reason, "a crash, not an exit") ||
		!strings.Contains(p.Actions[0].Reason, "boot time unread") {
		t.Fatalf("an unread boot time: %+v", p.Actions)
	}
}
