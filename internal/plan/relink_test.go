package plan

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A running agent with Remote Control whose home's account moved since its
// run was linked is relinked once: idle at its prompt, it gets a Relink
// naming both accounts and the line it types, the start's own name; a run
// relinked on the account a start picks now, a busy one, one with Remote
// Control off, or one whose account either side is unread is left. A switch
// back to the first account drops the link again, and relinks again.
//
// What it costs when this fails: after a cswap switch every agent's phone
// link is gone and nothing brings it back, or a relink is typed every round,
// or into a session's dialog, where it answers the dialog.
func TestARunWhoseAccountMovedIsRelinkedOnce(t *testing.T) {
	t.Parallel()
	now := time.Now()
	pick := func(label string, err error) func(string) (spec.Account, error) {
		return func(string) (spec.Account, error) { return spec.Account{Home: "work", Label: label}, err }
	}
	rc := agent("hub", "lead", "", "", 0, 0)
	rc.Effective.RemoteControl = true
	off := agent("hub", "lead", "", "", 0, 0)
	idle := Observed{Held: true, State: statecontract.Idle, Account: "first"}
	for _, c := range []struct {
		name   string
		a      Agent
		o      Observed
		picked func(string) (spec.Account, error)
		want   string
	}{
		{"moved", rc, idle, pick("second", nil), Relink},
		{"relinked on it already", rc, Observed{Held: true, State: statecontract.Idle, Account: "first", Relinked: "second"}, pick("second", nil), Leave},
		{"moved back", rc, Observed{Held: true, State: statecontract.Idle, Account: "first", Relinked: "second"}, pick("first", nil), Relink},
		{"not moved", rc, idle, pick("first", nil), Leave},
		{"busy", rc, Observed{Held: true, State: statecontract.Working, Account: "first"}, pick("second", nil), Leave},
		{"remote control off", off, idle, pick("second", nil), Leave},
		{"the run's account unread", rc, Observed{Held: true, State: statecontract.Idle}, pick("second", nil), Leave},
		{"the account now unread", rc, idle, pick("", nil), Leave},
		{"no pick", rc, idle, pick("second", errors.New("cswap's list is unread")), Leave},
	} {
		w := World{Project: "acme", Pick: c.picked}
		act, _, _ := classify(w, c.a, c.o, now)
		if act.Do != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, act.Do, act.Reason, c.want)
		}
	}
	act, _, _ := classify(World{Project: "acme", Pick: pick("second", nil)}, rc, idle, now)
	if want := "its home's account moved from first to second, which drops Remote Control: types /remote-control acme · hub once"; !strings.Contains(act.Reason, want) || act.Acct.Label != "second" {
		t.Errorf("the relink says %q on %q, want %q on second", act.Reason, act.Acct.Label, want)
	}
	if !(Plan{Actions: []Action{act}}).Drift() {
		t.Error("a plan with a relink is no drift, so nothing applies it")
	}
}

// A Relink types the start's own Remote Control line into the session
// through its launcher and logs a relinked line with the account it links
// on, which the next round reads; a launcher that cannot type logs the same
// line naming the loss, so it is said once and not tried every round; a
// send that fails is logged as failed and tried again.
//
// What it costs when this fails: the relink is never typed, or typed every
// round, or a tmux-less launcher's loss of Remote Control is never said.
func TestARelinkTypesTheStartsNameAndLogsTheAccount(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	act := Action{Do: Relink, Agent: "hub", Acct: spec.Account{Home: "work", Label: "second"}, Reason: "its home's account moved"}
	run := func(l *fakelauncher.Launcher) (*applied, []Result) {
		h, err := l.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}})
		if err != nil {
			t.Fatal(err)
		}
		x := &applied{l: l}
		return x, Apply(ctx, Plan{Project: "acme", Actions: []Action{act}}, agents, map[string]Observed{"hub": {Held: true, Handle: h}}, x.deps())
	}
	x, res := run(fakelauncher.New())
	if !strings.Contains(strings.Join(x.l.Calls, "\n"), "send hub: /remote-control acme · hub") || res[0].Err != "" {
		t.Errorf("typed %q, result %+v", x.l.Calls, res)
	}
	if len(x.lines) != 1 || x.lines[0].Action != spec.LedgerRelinked || x.lines[0].Account != "second" {
		t.Fatalf("logged %+v, want one relinked line on second", x.lines)
	}
	mute := fakelauncher.New()
	mute.Caps.Send = false
	x, res = run(mute)
	if len(x.lines) != 1 || x.lines[0].Action != spec.LedgerRelinked || !strings.HasPrefix(x.lines[0].Reason, "Remote Control lost: ") || res[0].Err != "" {
		t.Errorf("a launcher that cannot type logged %+v, result %+v", x.lines, res)
	}
	broken := fakelauncher.New()
	broken.Fail["send"] = errors.New("the pane is gone")
	x, res = run(broken)
	if len(x.lines) != 1 || x.lines[0].Action != spec.LedgerFailed || res[0].Err == "" {
		t.Errorf("a failed send logged %+v, result %+v", x.lines, res)
	}
}

// A relink on a session that shows Claude Code's Remote Control panel
// presses Enter, which takes the default, Continue, reads the pane until the
// panel is gone, and never moves to Disconnect; a panel Enter does not close
// is said as a failure, once, and the relink is still logged so it is not
// typed into the panel again.
//
// What it costs when this fails: a session stays stuck on the panel after
// an account switch, taking every key, until a person presses Continue.
func TestARelinkClosesTheRemotePanelWithContinue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	agents := []Agent{agent("hub", "lead", "", "", 0, 0)}
	act := Action{Do: Relink, Agent: "hub", Acct: spec.Account{Home: "work", Label: "second"}, Reason: "its home's account moved"}
	run := func(l *fakelauncher.Launcher) (*applied, []Result) {
		h, err := l.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}})
		if err != nil {
			t.Fatal(err)
		}
		x := &applied{l: l}
		return x, Apply(ctx, Plan{Project: "acme", Actions: []Action{act}}, agents, map[string]Observed{"hub": {Held: true, Handle: h}}, x.deps())
	}
	l := fakelauncher.New()
	l.RemotePanel = true
	x, res := run(l)
	calls := strings.Join(x.l.Calls, "\n")
	if res[0].Err != "" || strings.Count(calls, "enter hub") != 1 || strings.Contains(calls, "Disconnect") {
		t.Errorf("calls %q, result %+v: want one Enter and no error", calls, res)
	}
	if scr, _ := l.Screen(ctx, mustHandle(t, l)); spec.RemotePanelOpen(scr) {
		t.Error("the panel is still open after the relink")
	}
	if len(x.lines) != 1 || x.lines[0].Action != spec.LedgerRelinked {
		t.Errorf("logged %+v, want one relinked line", x.lines)
	}
	stuck := fakelauncher.New()
	stuck.RemotePanel, stuck.StuckPanel = true, true
	x, res = run(stuck)
	if res[0].Err == "" || len(x.lines) != 2 || x.lines[0].Action != spec.LedgerFailed || x.lines[1].Action != spec.LedgerRelinked {
		t.Errorf("a panel that stays open: lines %+v, result %+v", x.lines, res)
	}
	if n := strings.Count(strings.Join(x.l.Calls, "\n"), "enter hub"); n != 1 {
		t.Errorf("Enter pressed %d times in a stuck panel, want once", n)
	}
}

func mustHandle(t *testing.T, l *fakelauncher.Launcher) spec.Handle {
	t.Helper()
	hs, err := l.List(context.Background(), "acme")
	if err != nil || len(hs) != 1 {
		t.Fatalf("list: %v %v", hs, err)
	}
	return hs[0]
}
