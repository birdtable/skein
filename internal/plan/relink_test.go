package plan

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Claude Code that takes the link's name after /remote-control, and one
// that takes it as a message to Claude.
const (
	namedVersion = "2.1.346"
	bareVersion  = "2.1.355"
)

func onAccount(label string, err error) func(string) (spec.Account, error) {
	return func(string) (spec.Account, error) { return spec.Account{Home: "work", Label: label}, err }
}

// A running agent with Remote Control whose home's account moved since its
// run was linked gets a Relink, idle at its prompt, naming both accounts and
// the line it types. A run linked on the account a start picks now, a busy
// one, one with Remote Control off, or one whose account either side is
// unread is left, and so is one MaxRelinks tries saw no link for. A switch
// back to the first account drops the link again, and relinks again.
//
// What it costs when this fails: after a switch of account every agent's
// phone link is gone and nothing brings it back, or a relink is typed every
// round, or into a session's dialog, where it answers the dialog.
func TestARunWhoseAccountMovedIsRelinked(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rc := agent("hub", "lead", "", "", 0, 0)
	rc.Effective.RemoteControl = true
	off := agent("hub", "lead", "", "", 0, 0)
	idle := func(change func(*Observed)) Observed {
		o := Observed{Held: true, State: statecontract.Idle, Account: "first", Version: bareVersion}
		if change != nil {
			change(&o)
		}
		return o
	}
	for _, c := range []struct {
		name   string
		a      Agent
		o      Observed
		picked func(string) (spec.Account, error)
		want   string
	}{
		{"moved", rc, idle(nil), onAccount("second", nil), Relink},
		{"started on it, its binding older", rc, idle(func(o *Observed) { o.RanOn = "second" }), onAccount("second", nil), Leave},
		{"relinked on it already", rc, idle(func(o *Observed) { o.Relinked, o.RemoteLink = "second", "session_x" }), onAccount("second", nil), Leave},
		{"relinked on it already, its record unread", rc, idle(func(o *Observed) { o.Relinked, o.Version = "second", "" }), onAccount("second", nil), Leave},
		{"logged relinked, and its record holds no link", rc, idle(func(o *Observed) { o.Relinked = "second" }), onAccount("second", nil), Relink},
		{"the same, by a line that took its name", rc, idle(func(o *Observed) { o.Relinked, o.Version = "second", namedVersion }), onAccount("second", nil), Relink},
		{"the same, given up", rc, idle(func(o *Observed) { o.Relinked, o.UnlinkedOn, o.Unlinks = "second", "second", MaxRelinks }), onAccount("second", nil), Leave},
		{"tried on another, back on its start's", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks = "second", 1 }), onAccount("first", nil), Relink},
		{"back on its start's, given up there", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks = "first", MaxRelinks }), onAccount("first", nil), Leave},
		{"back on its start's, linked", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks, o.RemoteLink = "second", 1, "session_x" }), onAccount("first", nil), Leave},
		{"moved back", rc, idle(func(o *Observed) { o.Relinked = "second" }), onAccount("first", nil), Relink},
		{"tried, not yet given up", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks = "second", MaxRelinks-1 }), onAccount("second", nil), Relink},
		{"given up", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks = "second", MaxRelinks }), onAccount("second", nil), Leave},
		{"given up on another account", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks = "third", MaxRelinks }), onAccount("second", nil), Relink},
		{"linked by a person since a try", rc, idle(func(o *Observed) { o.UnlinkedOn, o.Unlinks, o.RemoteLink = "second", 1, "session_x" }), onAccount("second", nil), Leave},
		{"not moved, its link turned off by a person", rc, idle(nil), onAccount("first", nil), Leave},
		{"busy", rc, idle(func(o *Observed) { o.State = statecontract.Working }), onAccount("second", nil), Leave},
		{"waiting on a person", rc, idle(func(o *Observed) { o.State = statecontract.WaitingOnYou }), onAccount("second", nil), Leave},
		{"remote control off", off, idle(nil), onAccount("second", nil), Leave},
		{"the run's account unread", rc, idle(func(o *Observed) { o.Account = "" }), onAccount("second", nil), Leave},
		{"the account now unread", rc, idle(nil), onAccount("", nil), Leave},
		{"no pick", rc, idle(nil), onAccount("second", errors.New("cswap's list is unread")), Leave},
	} {
		act, _, _ := classify(World{Project: "acme", Pick: c.picked}, c.a, c.o, now)
		if act.Do != c.want {
			t.Errorf("%s: %s (%s), want %s", c.name, act.Do, act.Reason, c.want)
		}
	}
	for version, line := range map[string]string{namedVersion: "types /remote-control acme · hub", bareVersion: "types /remote-control", "": "types /remote-control"} {
		act, _, _ := classify(World{Project: "acme", Pick: onAccount("second", nil)}, rc, idle(func(o *Observed) { o.Version = version }), now)
		if want := "its home's account moved from first to second, which drops Remote Control: " + line; !strings.HasSuffix(act.Reason, want) || act.Acct.Label != "second" {
			t.Errorf("version %q: the relink says %q on %q, want it to end %q on second", version, act.Reason, act.Acct.Label, want)
		}
		if !(Plan{Actions: []Action{act}}).Drift() {
			t.Error("a plan with a relink is no drift, so nothing applies it")
		}
	}
}

// An idle agent whose record holds no link and whose account is unread on
// either side is left with a line that says so; one with a link, or whose
// record was not read, gets none (R5).
//
// What it costs when this fails: seats stay off Remote Control after a switch
// with nothing saying so, until a person finds them by hand.
func TestAnUnlinkedAgentWithAnAccountUnreadIsSaid(t *testing.T) {
	t.Parallel()
	a := agent("hub", "lead", "", "", 0, 0)
	a.Effective.RemoteControl = true
	for _, c := range []struct {
		name, ran, link, version, now string
		err                           error
		want                          string
	}{
		{"the run's unread", "", "", bareVersion, "second", nil, "the account its run is on is unread"},
		{"the pick failed", "first", "", bareVersion, "", errors.New("cswap's list is unread"), "now is unread: cswap's list is unread"},
		{"no label now", "first", "", bareVersion, "", nil, "a start would use now is unread"},
		{"it holds a link", "", "session_x", bareVersion, "second", nil, ""},
		{"its record unread", "", "", "", "second", nil, ""},
	} {
		o := Observed{Held: true, State: statecontract.Idle, Account: c.ran, RemoteLink: c.link, Version: c.version}
		act, _, _ := classify(World{Project: "acme", Pick: onAccount(c.now, c.err)}, a, o, time.Now())
		said := strings.Contains(act.Reason, "not linked again")
		if act.Do != Leave || said != (c.want != "") || !strings.Contains(act.Reason, c.want) {
			t.Errorf("%s: %s (%s), want a leave saying %q", c.name, act.Do, act.Reason, c.want)
		}
	}
}

// An agent pinned to an account other than its home's keeps its link when
// the home's account moves, and is left: the account it starts on is read
// through its pin.
//
// What it costs when this fails: skein types into, or restarts, an agent
// whose link never dropped.
func TestAPinnedAgentOnAnotherAccountIsNotRelinked(t *testing.T) {
	t.Parallel()
	a := agent("hub", "lead", "", "", 0, 0)
	a.Effective.RemoteControl, a.Effective.Account = true, "third"
	w := World{Project: "acme", Pick: func(pin string) (spec.Account, error) {
		return spec.Account{Home: "work", Label: cmp.Or(pin, "second")}, nil
	}}
	o := Observed{Held: true, State: statecontract.Idle, Account: "third", Version: bareVersion}
	if act, _, _ := classify(w, a, o, time.Now()); act.Do != Leave {
		t.Errorf("pinned: %s (%s), want %s", act.Do, act.Reason, Leave)
	}
	a.Effective.Account = ""
	if act, _, _ := classify(w, a, o, time.Now()); act.Do != Relink {
		t.Errorf("the same agent unpinned: %s (%s), want %s", act.Do, act.Reason, Relink)
	}
}

// A second change of account before the first relink ends makes one relink,
// on the latest account, and none once its link is seen there.
//
// What it costs when this fails: an agent is linked on an account nobody is
// signed in to, or is relinked once for every change it lived through.
func TestTwoAccountChangesEndInOneRelinkOnTheLatest(t *testing.T) {
	t.Parallel()
	now := time.Now()
	a := agent("hub", "lead", "", "", 0, 0)
	a.Effective.RemoteControl = true
	o := Observed{Held: true, State: statecontract.Idle, Account: "first", Version: bareVersion}
	// the first relink, on second, saw no link before the account moved on
	o.UnlinkedOn, o.Unlinks, o.UnlinkWhy = "second", 1, "no link was seen"
	w := World{Project: "acme", Pick: onAccount("third", nil)}
	act, _, _ := classify(w, a, o, now)
	if act.Do != Relink || act.Acct.Label != "third" || !strings.Contains(act.Reason, "from first to third") {
		t.Fatalf("after two changes: %s on %q (%s), want one relink from first to third", act.Do, act.Acct.Label, act.Reason)
	}
	// what the ledger then holds: linked on third, its record naming the link
	o.Relinked, o.RemoteLink = "third", "session_x"
	o.UnlinkedOn, o.Unlinks, o.UnlinkWhy = "", 0, ""
	if act, _, _ := classify(w, a, o, now); act.Do != Leave {
		t.Errorf("linked on third: %s (%s), want %s", act.Do, act.Reason, Leave)
	}
}

// An agent linked under its own name alone, or not linked after skein's
// tries, is parked for its full name only where a person allowed the move,
// a round resumes it, and it has been idle ParkFloor; the plan says what
// keeps every other one, naming the keys that allow it.
//
// What it costs when this fails: an agent's conversation is shared with
// another account with no person asked, one is closed and stays down, or one
// keeps the short name and nobody learns why.
func TestAFullNameTakesARestartAPersonAllowed(t *testing.T) {
	t.Parallel()
	now := time.Now()
	rc := agent("hub", "lead", "", "", 0, 0)
	rc.Effective.RemoteControl = true
	short := Observed{Held: true, State: statecontract.Idle, Account: "first", Relinked: "second", Version: bareVersion, RemoteLink: "session_x",
		Session: "11111111-1111-4111-8111-111111111111", IdleSince: now.Add(-2 * ParkFloor)}
	fits := World{Project: "acme", Pick: onAccount("second", nil), Rounds: true, MovesApproved: true}
	unlinked := short
	unlinked.RemoteLink = ""
	unlinked.Relinked, unlinked.UnlinkedOn, unlinked.Unlinks, unlinked.UnlinkWhy = "", "second", MaxRelinks, "no link was seen"
	for _, c := range []struct {
		name string
		w    func(*World)
		a    func(*Agent)
		o    Observed
		idle time.Duration
		do   string
		says string
	}{
		{"allowed", nil, nil, short, 0, Park, `on Remote Control as "hub", not "acme · hub"`},
		{"allowed, not linked", nil, nil, unlinked, 0, Park, "not on Remote Control since its account moved to second (no link was seen)"},
		{"not allowed", func(w *World) { w.MovesApproved = false }, nil, short, 0, Leave, "approve_moves = true"},
		{"no round follows", func(w *World) { w.Rounds = false }, nil, short, 0, Leave, "a round of the Engine"},
		{"adopted", nil, func(a *Agent) { a.Adopted = true }, short, 0, Leave, "only a new start gives it its full name"},
		{"the operator is with it", nil, func(a *Agent) { a.WithYou = "with you since 10:52Z" }, short, 0, Leave, "with you since 10:52Z: its restart waits"},
		{"idle a moment", nil, nil, short, time.Second, Leave, "restarted once it has been idle"},
	} {
		w, a, o := fits, rc, c.o
		if c.w != nil {
			c.w(&w)
		}
		if c.a != nil {
			c.a(&a)
		}
		if c.idle > 0 {
			o.IdleSince = now.Add(-c.idle)
		}
		act, _, _ := classify(w, a, o, now)
		if act.Do != c.do || !strings.Contains(act.Reason, c.says) || act.Relinks != (c.do == Park) {
			t.Errorf("%s: %s, relinks %v (%s), want %s saying %q", c.name, act.Do, act.Relinks, act.Reason, c.do, c.says)
		}
	}
}

// Status's note says which agent a switch left with no link, or with its own
// name alone, and what brings it back, and nothing of one linked by its start
// or by a line that took its name.
//
// What it costs when this fails: a person looks for an agent on their phone
// that is not there, and status says nothing is wrong.
func TestTheLinkNoteSaysWhatASwitchLeft(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		r             Runs
		version, link string
		want          string
	}{
		{"linked by its start", Runs{RanOn: "first"}, bareVersion, "session_x", ""},
		{"tried", Runs{UnlinkedOn: "second", Unlinks: 1, UnlinkWhy: "why"}, bareVersion, "", "not on Remote Control since its account moved to second (why); skein tries again while it is idle"},
		{"given up", Runs{UnlinkedOn: "second", Unlinks: MaxRelinks, UnlinkWhy: "why"}, bareVersion, "", "not on Remote Control since its account moved to second (why): type /remote-control in its session"},
		{"given up at the account dialog", Runs{UnlinkedOn: "second", Unlinks: MaxRelinks, UnlinkWhy: atAccountDialog}, bareVersion, "", "not on Remote Control since its account moved to second (it waits at Claude Code's dialog on a session of another account, which a person answers): answer it in its session, then type /remote-control there"},
		{"linked by a person since", Runs{UnlinkedOn: "second", Unlinks: MaxRelinks}, bareVersion, "session_x", `on Remote Control as "hub", not "acme · hub", since its account moved to second; a restart gives it its full name`},
		{"the short name", Runs{Relinked: "second"}, bareVersion, "session_x", `on Remote Control as "hub", not "acme · hub", since its account moved to second; a restart gives it its full name`},
		{"the line took its name", Runs{Relinked: "second"}, namedVersion, "session_x", ""},
		{"dropped again", Runs{Relinked: "second"}, bareVersion, "", "not on Remote Control: the link made after its account moved to second is gone; skein links it again while it is idle"},
	} {
		if got := LinkNote("acme", "hub", c.r, c.version, c.link); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

const (
	enableDialog = "Remote Control\n❯ 1. Enable Remote Control\n  2. Never mind\n"
	neverDialog  = "Remote Control\n  1. Enable Remote Control\n❯ 2. Never mind\n"
	linkedPanel  = "Remote Control\n  Disconnect this session\n❯ Continue\n"
	copyDialog   = "This session belongs to another account\n❯ 1. Copy to second and continue\n"
)

// A Relink types the line into the session, presses Enter only on "Enable
// Remote Control" and on the linked panel's Continue, and logs relinked only
// once the link is seen in the runtime's record. Anything else is logged
// unlinked with why, and is the result's error: a launcher that cannot type,
// a send that fails, a dialog on another choice or on another account, one
// Enter does not close, and a line no link follows.
//
// What it costs when this fails: status says an agent is linked that nobody
// can reach, or skein answers a question about a person's account.
func TestARelinkIsLoggedOnlyOnceTheLinkIsSeen(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		set   func(*fakelauncher.Launcher)
		why   string // "" for linked
		typed bool
		enter int
	}{
		{"linked at once", nil, "", true, 0},
		{"the enable dialog", func(l *fakelauncher.Launcher) { l.Dialogs = []string{enableDialog} }, "", true, 1},
		{"the dialog, then the panel", func(l *fakelauncher.Launcher) { l.Dialogs = []string{enableDialog, linkedPanel} }, "", true, 2},
		{"the cursor on Never mind", func(l *fakelauncher.Launcher) { l.Dialogs = []string{neverDialog} }, "cursor on another choice", true, 0},
		{"another account's dialog", func(l *fakelauncher.Launcher) { l.Dialogs = []string{copyDialog} }, "another account, which a person answers", true, 0},
		{"a dialog that stays", func(l *fakelauncher.Launcher) { l.Dialogs, l.StuckDialog = []string{enableDialog}, true }, "stays open after Enter", true, linkPresses},
		{"no link follows", func(l *fakelauncher.Launcher) { l.NoLink = true }, "no link was seen", true, 0},
		{"it cannot type", func(l *fakelauncher.Launcher) { l.Caps.Send = false }, "its launcher cannot type", false, 0},
		{"the send fails", func(l *fakelauncher.Launcher) { l.Fail["send"] = errors.New("the pane is gone") }, "the pane is gone", true, 0},
		{"its pane is unread", func(l *fakelauncher.Launcher) { l.Fail["screen"] = errors.New("no server") }, "nothing was typed: no server", false, 0},
	} {
		l := fakelauncher.New()
		h, err := l.Start(t.Context(), "acme", "hub", spec.Command{Argv: []string{"claude"}})
		if err != nil {
			t.Fatal(err)
		}
		if c.set != nil {
			c.set(l)
		}
		x := &applied{l: l}
		d := x.deps()
		d.Link = func(_ context.Context, _ string, o Observed) string { return l.Link(o.Handle) }
		act := Action{Do: Relink, Agent: "hub", Acct: spec.Account{Home: "work", Label: "second"}, Reason: "its home's account moved"}
		res := Apply(t.Context(), Plan{Project: "acme", Actions: []Action{act}}, []Agent{agent("hub", "lead", "", "", 0, 0)},
			map[string]Observed{"hub": {Held: true, Handle: h, Version: bareVersion}}, d)
		if len(x.lines) != 1 || len(res) != 1 || x.lines[0].Account != "second" {
			t.Errorf("%s: logged %+v, result %+v, want one of each on second", c.name, x.lines, res)
			continue
		}
		if c.why == "" && (x.lines[0].Action != spec.LedgerRelinked || res[0].Err != "") {
			t.Errorf("%s: logged %+v, result %+v, want relinked", c.name, x.lines[0], res[0])
		}
		if c.why != "" && (x.lines[0].Action != spec.LedgerUnlinked || !strings.Contains(x.lines[0].Reason, c.why) || !strings.Contains(res[0].Err, c.why)) {
			t.Errorf("%s: logged %+v, result %+v, want unlinked saying %q", c.name, x.lines[0], res[0], c.why)
		}
		enters := 0
		for _, call := range l.Calls {
			if call == "enter hub" {
				enters++
			}
		}
		if typed := slices.Contains(l.Calls, "send hub: /remote-control"); typed != c.typed || enters != c.enter {
			t.Errorf("%s: calls %q, want typed %v and %d Enter", c.name, l.Calls, c.typed, c.enter)
		}
	}
}

// A session that stands at a dialog before the relink has nothing typed into
// it. At the runtime's dialog on another account's session no key is pressed
// either, however often the rounds try, and the log says a person answers it.
// A dialog of Remote Control's own that was left open is answered as one the
// line opened.
//
// What it costs when this fails: the line is lost in the dialog, or it
// answers for a person whether another account may read the conversation.
func TestNothingIsTypedIntoADialogAlreadyOpen(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, open, why string
		enter           int
	}{
		{"another account's dialog", copyDialog, atAccountDialog, 0},
		{"the same, its other choices alone in sight", "❯ 2. Change login\n  4. Continue, and don't ask again for second\n", atAccountDialog, 0},
		{"the enable dialog", enableDialog, "", 1},
	} {
		l := fakelauncher.New()
		h, err := l.Start(t.Context(), "acme", "hub", spec.Command{Argv: []string{"claude"}})
		if err != nil {
			t.Fatal(err)
		}
		l.OpenDialog(h, c.open)
		x := &applied{l: l}
		d := x.deps()
		d.Link = func(_ context.Context, _ string, o Observed) string { return l.Link(o.Handle) }
		act := Action{Do: Relink, Agent: "hub", Acct: spec.Account{Home: "work", Label: "second"}, Reason: "its home's account moved"}
		tries := MaxRelinks
		if c.why == "" {
			tries = 1
		}
		for range tries {
			Apply(t.Context(), Plan{Project: "acme", Actions: []Action{act}}, []Agent{agent("hub", "lead", "", "", 0, 0)},
				map[string]Observed{"hub": {Held: true, Handle: h, Version: bareVersion}}, d)
		}
		if len(x.lines) != tries {
			t.Fatalf("%s: logged %+v, want %d lines", c.name, x.lines, tries)
		}
		for _, line := range x.lines {
			if linked := line.Action == spec.LedgerRelinked; linked != (c.why == "") || !strings.Contains(line.Reason, c.why) {
				t.Errorf("%s: logged %+v, want it to say %q", c.name, line, c.why)
			}
		}
		enters := 0
		for _, call := range l.Calls {
			if strings.HasPrefix(call, "send ") {
				t.Errorf("%s: %q was typed into the open dialog", c.name, call)
			}
			if call == "enter hub" {
				enters++
			}
		}
		if enters != c.enter {
			t.Errorf("%s: %d Enter, want %d", c.name, enters, c.enter)
		}
	}
}

// An agent parked for its full name is resumed by the next round, in its own
// conversation and on the account a person approved the move to, though
// every other parked agent waits for a note.
//
// What it costs when this fails: skein closes an agent for its link's name
// and leaves it down.
func TestAnAgentParkedForItsNameIsResumed(t *testing.T) {
	t.Parallel()
	a := agent("hub", "lead", "", "", 0, 0)
	a.Parked, a.OnDemand = true, true
	w := World{Project: "acme", Pick: onAccount("second", nil), Rounds: true, MovesApproved: true}
	o := Observed{Account: "first", Session: "11111111-1111-4111-8111-111111111111"}
	if act, _, _ := classify(w, a, o, time.Now()); act.Do == Resume || act.Do == Start {
		t.Errorf("parked for anything else: %s (%s)", act.Do, act.Reason)
	}
	a.Relinking = true
	if act, _, _ := classify(w, a, o, time.Now()); act.Do != Resume {
		t.Errorf("parked for its name: %s (%s), want %s", act.Do, act.Reason, Resume)
	}
}
