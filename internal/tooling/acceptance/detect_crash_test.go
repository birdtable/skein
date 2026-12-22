package acceptance

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Through the binary against the fake tmux: an on-demand builder whose pane
// is dead and whose last start is from before the machine booted crashed with
// its host, so up restarts it and does not leave it asleep.
//
// What it costs when this fails: after a reboot every on-demand agent the
// crash killed is put to sleep with its work half done.
func TestADeadPaneAfterAHostRebootIsARestartNotASleep(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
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
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("start", "builder", "--apply"); r.Code != 0 {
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
	if r := run("plan"); !strings.Contains(r.Out(), "a crash, not an exit") {
		t.Fatalf("plan: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "a crash, not an exit") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
}
