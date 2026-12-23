package acceptance

import (
	"context"
	"fmt"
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
// its host, so it is started again, by up or by a round of the Engine's
// that came first, and is not left asleep.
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
builder-1 = { kind = "builder", repo = "me/tidy", start = "on-demand" }

[sweep]
restart = false
`)
	wt := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder-1")
	pushed(t, wt)
	if r := run("fleet", "init", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}

	// The machine cannot be rebooted, so the last start is put before its
	// boot, and before the builder goes down: the Engine's rounds run beside
	// this, and one that read the dead pane first would rightly read an exit.
	book := &ledger.Engine{
		Records: func(state string) spec.LedgerRecorder { return engineclient.AtSocket(state) },
		Reads:   func(state string) spec.EngineLedger { return engineclient.AtSocket(state) },
		Machine: event.LocalMachine,
	}
	state := paths.Dirs{State: stateOf(env)}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := book.Add(ctx, state, ledger.Line{
		Schema: ledger.Schema, At: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		Project: "tidy", Agent: "builder-1", Action: ledger.Started, Reason: "declared, not running",
	}); err != nil {
		t.Fatal(err)
	}
	downByItself(t, env, "builder-1", wt)
	dry := run("fleet", "start", "-n")
	up := run("fleet", "start", "--apply")

	// a round may start the builder before either command does: the ledger
	// says who did, and why
	l, all := crashRestart(t, book, state)
	if l.Agent == "" {
		t.Fatalf("nothing started the builder-1 again as crashed:\n%s\nplan: exit %d:\n%s\nup --apply: exit %d:\n%s", all, dry.Code, dry.Out(), up.Code, up.Out())
	}
	if l.By == plan.BySkein {
		return
	}
	if !strings.Contains(dry.Out(), crashNotExit) {
		t.Errorf("plan: exit %d:\n%s", dry.Code, dry.Out())
	}
	if up.Code != 0 || !strings.Contains(up.Out(), crashNotExit) {
		t.Errorf("up --apply: exit %d:\n%s", up.Code, up.Out())
	}
}

// crashNotExit is how a plan and the ledger say the host took an agent down.
const crashNotExit = "a crash, not an exit"

// crashRestart is tidy's ledger line that started its builder again as
// crashed, waited for up to 30 s, since a round's start may still be under
// way; one with no agent where none came. all is the ledger as last read.
func crashRestart(t *testing.T, book *ledger.Engine, state paths.Dirs) (l ledger.Line, all string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; pauseFor(t, 200*time.Millisecond) {
		lines, _, err := book.Lines(state, "tidy")
		if err != nil {
			t.Fatal(err)
		}
		var said strings.Builder
		for _, l := range lines {
			if l.Agent == "builder-1" && (l.Action == ledger.Started || l.Action == ledger.Resumed) && strings.Contains(l.Reason, crashNotExit) {
				return l, ""
			}
			fmt.Fprintf(&said, "%s %s %s by %s: %s\n", l.At.Format(time.TimeOnly), l.Action, l.Agent, l.By, l.Reason)
		}
		if time.Now().After(end) {
			return ledger.Line{}, said.String()
		}
	}
}

// unreadBootReadsNoCrash is the half the binary cannot be driven to: nothing
// outside it makes its boot time unreadable, so the detector is handed an
// unread one and the plan is made from what it says.
func unreadBootReadsNoCrash(t *testing.T) {
	t.Helper()
	w := plan.World{
		Project:  "tidy",
		Agents:   []plan.Agent{{Name: "builder-1", Kind: "builder", OnDemand: true}},
		Observed: map[string]plan.Observed{"builder-1": {Dead: true, Session: "s1", RanAt: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), EndSeen: spec.No}},
	}
	observe.Crash(&w, observe.Crashes{Boot: func() (*time.Time, []string) { return nil, []string{"boot time: not read"} }})
	p := plan.Make(t.Context(), w, new(guard.Registry), time.Now())
	if len(p.Actions) != 1 || p.Actions[0].Do != plan.Sleep || strings.Contains(p.Actions[0].Reason, crashNotExit) ||
		!strings.Contains(p.Actions[0].Reason, "boot time unread") {
		t.Fatalf("an unread boot time: %+v", p.Actions)
	}
}
