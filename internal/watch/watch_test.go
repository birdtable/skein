package watch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

var t0 = time.Date(2026, 10, 21, 2, 0, 0, 0, time.UTC)

func ev(minute int, kind string, data map[string]any) spec.SpoolEvent {
	return spec.SpoolEvent{TS: t0.Add(time.Duration(minute) * time.Minute), Agent: "builder-2", Session: "s1", Kind: kind, Data: data}
}

var builder = Agent{Name: "builder-2", Kind: "builder", Parent: "shop-lead", Session: "s1"}

// An instruction from another session, then no tool step for stall_after
// while not waiting, is stalled: at 15 minutes and not at 14, with a fake
// clock; and the threshold
// is the one Assess is given.
//
// What it costs when this fails: a builder that refused its lead's
// instruction, or never started on it, reads as idle until morning.
func TestStalledIsAnInstructionThenSilenceAtFifteenMinutes(t *testing.T) {
	events := []spec.SpoolEvent{
		ev(0, spec.SpoolToolBefore, map[string]any{"tool": "Bash"}),
		ev(1, spec.SpoolTurnEnd, nil),
		ev(2, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"}),
		ev(3, spec.SpoolAttention, map[string]any{"why": "idle"}),
	}
	idle := builder
	idle.State = contract.Idle
	if f := Assess(idle, events, t0.Add(16*time.Minute), Defaults); len(f) != 0 {
		t.Errorf("stalled at 14 minutes: %+v", f)
	}
	f := Assess(idle, events, t0.Add(17*time.Minute), Defaults)
	if len(f) != 1 || f[0].Kind != Stalled || !f[0].Operator || f[0].Lead != "shop-lead" || !f[0].Since.Equal(t0.Add(2*time.Minute)) ||
		f[0].Line(t0.Add(17*time.Minute)) != "builder-2 stalled for 15m: an instruction from shop-lead at 02:02Z, then no tool step, no message and no turn end" {
		t.Errorf("%+v", f)
	}
	acted := append(slices.Clone(events), ev(5, spec.SpoolMessageSent, map[string]any{"to": "shop-lead"}))
	if f := Assess(idle, acted, t0.Add(60*time.Minute), Defaults); len(f) != 0 {
		t.Errorf("an agent that answered was stalled: %+v", f)
	}
	waiting := builder
	waiting.State, waiting.Note = contract.WaitingOnYou, "permission prompt"
	if f := Assess(waiting, events, t0.Add(60*time.Minute), Defaults); len(f) != 1 || f[0].Kind != WaitingPermission {
		t.Errorf("an agent waiting on the operator is waiting, never stalled: %+v", f)
	}
	other := append([]spec.SpoolEvent{}, events...)
	for i := range other {
		other[i].Session = "s0"
	}
	if f := Assess(idle, other, t0.Add(60*time.Minute), Defaults); len(f) != 1 || f[0].Kind != HookSilent {
		t.Errorf("another session's events were read as this one's: %+v", f)
	}
	// stall_after is the threshold given, not the default's: at 0 the same
	// instruction stalls a minute after it came
	if f := Assess(idle, events[2:3], t0.Add(3*time.Minute), Thresholds{}); len(f) != 1 || f[0].Kind != Stalled {
		t.Errorf("a stall_after of 0 found no stall: %+v", f)
	}
}

// A stall comes due at stall_after past the instruction no step answered,
// and a working agent's silence at stall_after past its last event, the
// first of the two; an answered instruction, an agent waiting on a person,
// and a stall already due wait on no time.
//
// What it costs when this fails: the worker's rounds move on events, and a
// stall is the absence of one: it would be told at the next safety round,
// or never where that round is off.
func TestAStallComesDueAtStallAfter(t *testing.T) {
	t.Parallel()
	asked := []spec.SpoolEvent{
		ev(0, spec.SpoolTurnEnd, nil),
		ev(2, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"}),
	}
	idle := builder
	idle.State = contract.Idle
	if got := StallDue(idle, asked, t0.Add(5*time.Minute), Defaults); !got.Equal(t0.Add(17 * time.Minute)) {
		t.Errorf("an unanswered instruction comes due at %s, want 02:17Z", got)
	}
	if got := StallDue(idle, asked, t0.Add(17*time.Minute), Defaults); !got.IsZero() {
		t.Errorf("a stall already due comes due again at %s", got)
	}
	answered := append(slices.Clone(asked), ev(3, spec.SpoolToolBefore, map[string]any{"tool": "Bash"}))
	if got := StallDue(idle, answered, t0.Add(5*time.Minute), Defaults); !got.IsZero() {
		t.Errorf("an answered instruction comes due at %s", got)
	}
	working := builder
	working.State = contract.Working
	if got := StallDue(working, answered, t0.Add(5*time.Minute), Defaults); !got.Equal(t0.Add(18 * time.Minute)) {
		t.Errorf("a working agent's silence comes due at %s, want 02:18Z", got)
	}
	waiting := builder
	waiting.State, waiting.Note = contract.WaitingOnYou, "permission prompt"
	if got := StallDue(waiting, asked, t0.Add(5*time.Minute), Defaults); !got.IsZero() {
		t.Errorf("an agent waiting on a person comes due at %s", got)
	}
	empty := idle
	none := 0
	empty.Inbox = &none
	if got := StallDue(empty, asked, t0.Add(5*time.Minute), Defaults); !got.IsZero() {
		t.Errorf("an idle agent with an empty inbox comes due at %s", got)
	}
}

// An instruction answered by text alone, or handed to background tasks,
// ends its turn: turn.end clears the stall.
//
// What it costs when this fails: the lead is told a working agent is
// stalled, and two turns at full context go to "NOT blocked".
func TestAnInstructionAnsweredInTextWithATurnEndIsNotStalled(t *testing.T) {
	for _, end := range []map[string]any{nil, {"background_tasks": float64(2)}} {
		events := []spec.SpoolEvent{
			ev(2, spec.SpoolTurnStart, map[string]any{"from": "shop-lead"}),
			ev(3, spec.SpoolTurnEnd, end),
		}
		for _, st := range []contract.State{contract.Idle, contract.Working} {
			a := builder
			a.State = st
			for _, f := range Assess(a, events, t0.Add(60*time.Minute), Defaults) {
				if f.Kind == Stalled {
					t.Errorf("%v, turn.end %v: %+v", st, end, f)
				}
			}
		}
	}
}

// A hub or a lead idle at its prompt with nothing in its inbox is waiting
// for its next message, not stalled, however long since a message reached
// it with no tool step after: only busy without progress is. The same
// agent busy, or idle with a note it never took, or with an inbox that
// would not read, is still stalled.
//
// What it costs when this fails: the hub, correctly idle all night, pages
// the operator as stalled, and a real stall reads as one more false alarm.
func TestAnIdleAgentWithAnEmptyInboxIsNotStalled(t *testing.T) {
	events := []spec.SpoolEvent{
		ev(0, spec.SpoolTurnStart, map[string]any{"from": "builder-2"}),
		ev(1, spec.SpoolAttention, map[string]any{"why": "idle"}),
	}
	none, one := 0, 1
	at := t0.Add(60 * time.Minute)
	for _, c := range []struct {
		name  string
		state contract.State
		inbox *int
		stall bool
	}{
		{"idle, the inbox empty", contract.Idle, &none, false},
		{"starting, the inbox empty", contract.Starting, &none, false},
		{"idle, a note waiting", contract.Idle, &one, true},
		{"idle, the inbox unread", contract.Idle, nil, true},
		{"busy, the inbox empty", contract.Working, &none, true},
	} {
		a := builder
		a.State, a.Inbox = c.state, c.inbox
		f := Assess(a, events, at, Defaults)
		got := slices.ContainsFunc(f, func(f Finding) bool { return f.Kind == Stalled })
		if got != c.stall {
			t.Errorf("%s: stalled %v, want %v: %+v", c.name, got, c.stall, f)
		}
	}
}

// Waiting reads the runtime's waitingFor: a permission or input, the lead
// told at once, the operator only past wait_after, since Claude's own push
// has the first ten minutes.
func TestWaitingOnInputAndPermission(t *testing.T) {
	a := builder
	a.State = contract.WaitingOnYou
	for note, kind := range map[string]string{"permission prompt": WaitingPermission, "sandbox request": WaitingPermission, "input needed": WaitingInput, "dialog open": WaitingInput, "": Waiting} {
		a.Note = note
		f := Assess(a, []spec.SpoolEvent{ev(0, spec.SpoolAttention, map[string]any{"why": "permission"})}, t0.Add(9*time.Minute), Defaults)
		if len(f) != 1 || f[0].Kind != kind || f[0].Operator {
			t.Errorf("%q: %+v", note, f)
		}
		if f := Assess(a, []spec.SpoolEvent{ev(0, spec.SpoolAttention, nil)}, t0.Add(11*time.Minute), Defaults); !f[0].Operator {
			t.Errorf("%q past wait_after did not reach the operator", note)
		}
	}
	if f := Assess(a, nil, t0, Defaults); len(f) != 1 || !f[0].Since.IsZero() || f[0].Operator {
		t.Errorf("a wait with no attention event: %+v", f)
	}
}

// A working agent silent past stall_after names its step; one with a
// background task listed is not silent; one alive with no event at all is
// hook not firing; one not running is nothing.
// A round whose events could not be read judges no running agent from
// them: not its hook as silent, not a stall, not a limit; the same agent
// with its events read and none for it is HookSilent.
//
// What it costs when this fails: an Engine that does not answer one round's
// read tells every lead that each of its working seats' hooks stopped, as
// all 16 seats were flagged at 20:52:28Z on 10 Dec.
func TestUnreadEventsAreNotAHookThatStopped(t *testing.T) {
	t.Parallel()
	w := builder
	w.State = contract.Working
	w.EventsUnread = true
	if f := Assess(w, nil, t0.Add(time.Hour), Defaults); len(f) != 0 {
		t.Errorf("with its events unread: %+v, want no finding", f)
	}
	w.EventsUnread = false
	if f := Assess(w, nil, t0.Add(time.Hour), Defaults); len(f) != 1 || f[0].Kind != HookSilent {
		t.Errorf("with its events read and none: %+v, want HookSilent", f)
	}
}

func TestSilentAndHookSilent(t *testing.T) {
	w := builder
	w.State = contract.Working
	f := Assess(w, []spec.SpoolEvent{ev(0, spec.SpoolToolBefore, map[string]any{"tool": "Bash", "target": "npm test"})}, t0.Add(22*time.Minute), Defaults)
	if len(f) != 1 || f[0].Kind != Silent || !strings.Contains(f[0].Line(t0.Add(22*time.Minute)), "silent for 22m: working, and nothing since: Bash npm test") {
		t.Errorf("%+v", f)
	}
	bg := []spec.SpoolEvent{ev(0, spec.SpoolTurnEnd, map[string]any{"background_tasks": float64(1)}), ev(1, spec.SpoolToolBefore, nil)}
	if f := Assess(w, bg, t0.Add(60*time.Minute), Defaults); len(f) != 0 {
		t.Errorf("a background task's wait is silent: %+v", f)
	}
	if f := Assess(w, nil, t0, Defaults); len(f) != 1 || f[0].Kind != HookSilent {
		t.Errorf("%+v", f)
	}
	down := builder
	down.State = contract.Exited
	if f := Assess(down, nil, t0, Defaults); f != nil {
		t.Errorf("%+v", f)
	}
	hub := Agent{Name: "hub", Parent: "operator", State: contract.Working}
	if f := Assess(hub, nil, t0, Defaults); f[0].Lead != "" {
		t.Error("the operator is told as a lead")
	}
	if Minutes(185*time.Minute) != "3h05m" || Minutes(-time.Minute) != "0m" {
		t.Error("Minutes")
	}
}

// A round tells the lead through the inbox and the operator through the
// notifier, once per episode over three rounds, retries a failed send, and
// a closed episode is forgotten.
func TestARoundTellsEachOnce(t *testing.T) {
	fake := &nfake.Fake{}
	var posted []spec.InboxNote
	var recorded []spec.SpoolEvent
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return t0.Add(20 * time.Minute) }, Notifier: fake,
		Post: func(_ context.Context, _ paths.Dirs, _, _ string, n spec.InboxNote) error {
			posted = append(posted, n)
			return nil
		},
		Record: func(_ paths.Dirs, e spec.SpoolEvent) error { recorded = append(recorded, e); return nil }}
	f := []Finding{{Agent: "builder-2", Kind: Stalled, Since: t0, Lead: "shop-lead", Operator: true, Detail: "x"}}
	for range 3 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 1 || len(fake.Sent) != 1 || len(recorded) != 2 || !strings.Contains(posted[0].Text, "acts on nothing") {
		t.Errorf("%d posted, %d pushed, %d recorded", len(posted), len(fake.Sent), len(recorded))
	}
	if fake.Sent[0].Title != "acme: builder-2 stalled" || fake.Sent[0].Body != f[0].Line(t0.Add(20*time.Minute)) {
		t.Errorf("%+v", fake.Sent[0])
	}
	if _, err := Round(context.Background(), "acme", nil, d); err != nil {
		t.Fatal(err)
	}
	broken := &nfake.Fake{Err: errors.New("ntfy answered 502")}
	d.Notifier = broken
	sent, _ := Round(context.Background(), "acme", f, d)
	if len(sent) != 2 || sent[1].Err == "" {
		t.Errorf("%+v", sent)
	}
	broken.Err = nil
	d.Now = func() time.Time { return t0.Add(21 * time.Minute) }
	if sent, _ := Round(context.Background(), "acme", f, d); len(sent) != 1 || len(broken.Sent) != 1 {
		t.Errorf("a failed push was not tried again: %+v", sent)
	}
}

// An agent at Claude's trust dialog reaches the operator at once:
// no hook fires there, so no attention event will ever start the wait.
//
// What it costs when this fails: a repo nobody trusted holds its agent at
// the dialog all night, and nobody is paged.
func TestAnAgentAtTheTrustDialogPagesAtOnce(t *testing.T) {
	a := builder
	a.State = contract.WaitingOnYou
	a.Note = contract.NeedTrust + ": /box/acme/repos/shop"
	f := Assess(a, nil, t0, Defaults)
	if len(f) != 1 || f[0].Kind != WaitingTrust || !f[0].Operator || !strings.Contains(f[0].Detail, "/box/acme/repos/shop") {
		t.Errorf("%+v", f)
	}
}

// A wait the runtime calls "dialog open" is named by the hook's own
// attention event: idle at its prompt is not a dialog, a permission names its
// tool, and no event or a type skein does not know says it is unread, never a
// dialog. Each names the agent's kind, or that it is unread.
//
// What it costs when this fails: a lead reads an idle agent as a dialog,
// fetches a person instead of sending a message, and the agent sits.
func TestADialogOpenNoteIsNamedByTheHooksType(t *testing.T) {
	a := builder
	a.State = contract.WaitingOnYou
	a.Note = "dialog open"
	for name, c := range map[string]struct {
		data map[string]any
		want string
	}{
		"idle":       {map[string]any{"why": "idle", "type": "idle_prompt"}, "idle at its prompt (idle_prompt), not at a dialog; its kind is builder"},
		"permission": {map[string]any{"why": "permission", "type": "permission_prompt", "tool": "Bash"}, "permission prompt for Bash (permission_prompt); its kind is builder"},
		"unknown":    {map[string]any{"why": "new_kind", "type": "new_kind"}, "waiting, hook type new_kind (not one skein knows); its kind is builder"},
		"no type":    {map[string]any{}, "the runtime says a dialog is open; the hook's type is unread; its kind is builder"},
	} {
		f := Assess(a, []spec.SpoolEvent{ev(0, spec.SpoolAttention, c.data)}, t0.Add(time.Minute), Defaults)
		if len(f) != 1 || f[0].Detail != c.want || strings.Contains(f[0].Detail, "dialog open") {
			t.Errorf("%s: %+v", name, f)
		}
	}
	f := Assess(a, nil, t0, Defaults)
	if len(f) != 1 || !strings.Contains(f[0].Detail, "type unread") {
		t.Errorf("no event: %+v", f)
	}
	a.Kind = ""
	if f := Assess(a, nil, t0, Defaults); len(f) != 1 || !strings.HasSuffix(f[0].Detail, "; its kind is unread") || f[0].Lead != "shop-lead" {
		t.Errorf("no kind: %+v", f)
	}
}

// A wait at a permission prompt is told to the agent's lead with the call
// the prompt asks for, as the hook's attention line recorded it, whether
// the runtime's note names the prompt or only says a dialog is open, and
// once where status's note already names it; a note status added to after
// a semicolon is still a permission wait; with no call recorded it says the
// prompt alone.
//
// What it costs when this fails: the lead reads "permission prompt" and
// can't tell the agent which route to take instead, and the agent sits.
func TestAPermissionWaitNamesItsCallToTheLead(t *testing.T) {
	t.Parallel()
	a := builder
	a.State, a.Note = contract.WaitingOnYou, "permission prompt"
	attn := []spec.SpoolEvent{ev(0, spec.SpoolAttention, map[string]any{"why": "permission", "tool": "Bash", "call": "Bash: git add -A"})}
	if f := Assess(a, attn, t0.Add(time.Minute), Defaults); len(f) != 1 || f[0].Kind != WaitingPermission || f[0].Lead != "shop-lead" || f[0].Detail != "permission prompt for Bash: git add -A" {
		t.Errorf("%+v", f)
	}
	a.Note = "dialog open"
	if f := Assess(a, attn, t0.Add(time.Minute), Defaults); len(f) != 1 || !strings.HasPrefix(f[0].Detail, "permission prompt for Bash: git add -A") {
		t.Errorf("a dialog open: %+v", f)
	}
	a.Note = "permission prompt; it asks for Bash: git add -A; 2 notes held"
	if f := Assess(a, attn, t0.Add(time.Minute), Defaults); len(f) != 1 || f[0].Kind != WaitingPermission || strings.Count(f[0].Detail, "git add -A") != 1 {
		t.Errorf("a note status added to: %+v", f)
	}
	a.Note = "permission prompt"
	bare := []spec.SpoolEvent{ev(0, spec.SpoolAttention, map[string]any{"why": "permission", "tool": "Bash"})}
	if f := Assess(a, bare, t0.Add(time.Minute), Defaults); len(f) != 1 || f[0].Detail != "permission prompt" {
		t.Errorf("no call recorded: %+v", f)
	}
}

// A conversation held by a process skein did not start is told to the lead
// and the operator once, in words that say the notes wait, over any number
// of rounds.
//
// What it costs when this fails: every note to the agent sits behind a queue
// line that says room will free, and nobody is told it never will.
func TestAnOutsideHoldIsToldOnce(t *testing.T) {
	fake := &nfake.Fake{}
	var posted []spec.InboxNote
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return t0 }, Notifier: fake,
		Post: func(_ context.Context, _ paths.Dirs, _, _ string, n spec.InboxNote) error {
			posted = append(posted, n)
			return nil
		}}
	f := []Finding{OutsideFinding("builder-2", "shop-lead", "held: session abc12345 is already held by pid 77, resumed by hand outside skein")}
	for range 3 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 1 || posted[0].Text == "" || !strings.Contains(posted[0].Text, "pid 77") || len(fake.Sent) != 1 || fake.Sent[0].Title != "acme: builder-2 held outside skein" {
		t.Errorf("%d posted, %d pushed: %+v %+v", len(posted), len(fake.Sent), posted, fake.Sent)
	}
	if got := OutsideFinding("hub", "operator", "x"); got.Lead != "" || !got.Operator {
		t.Errorf("the operator is told as a lead, or not told: %+v", got)
	}
}

// A note that waits in an inbox for held_after is a finding that names
// the agent's lead and the agents who wrote it, whatever state the agent is
// in. Before held_after nothing is said. It asks nothing of them, so
// it is one line in the record, read by status and the morning report, and
// posted to no inbox.
//
// What it costs when this fails: a wind-down order sits in an inbox for an
// hour unseen, or, posted, each held note forces its sender and lead a turn.
func TestANoteHeldPastHeldAfterIsRecordedOnceAndPostedToNoOne(t *testing.T) {
	t.Parallel()
	a := Agent{Name: "builder-2", Parent: "shop-lead", State: contract.Unknown, Held: 2, HeldSince: t0, HeldFrom: []string{"hub", "shop-lead", "builder-2"}}
	if f := Assess(a, nil, t0.Add(4*time.Minute), Defaults); len(f) != 0 {
		t.Errorf("held 4m: %+v", f)
	}
	now := t0.Add(7 * time.Minute)
	f := Assess(a, nil, now, Defaults)
	if len(f) != 1 || f[0].Kind != NoteHeld || f[0].Lead != "shop-lead" || !slices.Equal(f[0].Senders, []string{"hub"}) || f[0].Operator {
		t.Fatalf("%+v", f)
	}
	hub := a
	hub.Parent = "operator"
	if f := Assess(hub, nil, now, Defaults); len(f) != 1 || f[0].Lead != "" || !f[0].Operator {
		t.Errorf("an agent of the operator's: %+v", f)
	}

	posted := map[string][]string{}
	var recorded []spec.SpoolEvent
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now }, Post: func(_ context.Context, _ paths.Dirs, _, to string, n spec.InboxNote) error {
		posted[to] = append(posted[to], n.Text)
		return nil
	},
		Record: func(_ paths.Dirs, e spec.SpoolEvent) error { recorded = append(recorded, e); return nil }}
	for range 3 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 0 {
		t.Fatalf("posted %v", posted)
	}
	if len(recorded) != 1 || recorded[0].Str("finding") != NoteHeld || recorded[0].Str("to") != Logged {
		t.Errorf("recorded %+v", recorded)
	}
}

// An agent skein started with no session yet, at a dialog, is waiting from
// that start: a previous session's attention event is not this start's.
// With no earlier session the same start is the control.
//
// What it costs when this fails: the finding says the agent has waited since
// before the start it describes, and the operator is pushed too soon.
func TestAWaitWithNoSessionYetDatesFromThisStart(t *testing.T) {
	prev := ev(1, spec.SpoolAttention, map[string]any{"why": "idle", "type": "idle_prompt"})
	prev.Session = "s0"
	start := t0.Add(30 * time.Minute)
	a := Agent{Name: "builder-2", Kind: "builder", Parent: "shop-lead", State: contract.WaitingOnYou, Note: "its pane runs and Claude has no session yet", Started: start}
	for name, events := range map[string][]spec.SpoolEvent{"after a session that ended": {prev}, "the first start": nil} {
		f := Assess(a, events, start.Add(time.Minute), Defaults)
		if len(f) != 1 || !f[0].Since.Equal(start) {
			t.Errorf("%s: want one finding since %s, got %+v", name, start, f)
		}
	}
}

// A note held for a recipient that is working raises nothing, since it
// takes the note when its turn ends; one still held once it is idle raises
// exactly one finding, and it is posted to no one, a line in the
// record once, since a notice that asks for nothing forces a turn.
//
// What it costs when this fails: a lead mid-task is stopped by "there is
// nothing to run" seven times in a day, 641 times in a week across the
// fleet, and learns to skim the alerts that name a real action.
func TestANoteHeldForAWorkingAgentRaisesNothingAndOneStillHeldWhenIdleIsOnlyRecorded(t *testing.T) {
	t.Parallel()
	a := Agent{Name: "shop-lead", Parent: "hub", State: contract.Working, Held: 1, HeldSince: t0, HeldFrom: []string{"builder-2"}}
	now := t0.Add(7 * time.Minute)
	held := func(a Agent) (out []Finding) {
		for _, f := range Assess(a, nil, now, Defaults) {
			if f.Kind == NoteHeld {
				out = append(out, f)
			}
		}
		return out
	}
	if f := held(a); len(f) != 0 {
		t.Errorf("held for a working agent: %+v", f)
	}
	a.State = contract.Idle
	f := held(a)
	if len(f) != 1 {
		t.Fatalf("still held when idle: %+v", f)
	}
	var posted []spec.InboxNote
	var recorded []spec.SpoolEvent
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now }, Post: func(_ context.Context, _ paths.Dirs, _, _ string, n spec.InboxNote) error {
		posted = append(posted, n)
		return nil
	},
		Record: func(_ paths.Dirs, e spec.SpoolEvent) error { recorded = append(recorded, e); return nil }}
	for range 2 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 0 {
		t.Errorf("a held-note notice was posted: %+v", posted)
	}
	if len(recorded) != 1 || recorded[0].Str("to") != Logged {
		t.Errorf("recorded %+v, want one line to %q", recorded, Logged)
	}
}

// A fault of the host reaches the operator once while it lasts, and
// no agent's inbox, since no agent can act on it; once it clears and comes
// back it is told again.
//
// What it costs when this fails: a host fault pages the operator every
// round of a night, or never, while every control fails with it.
func TestAHostFaultIsToldToTheOperatorOnce(t *testing.T) {
	t.Parallel()
	fake := &nfake.Fake{}
	var posted []spec.InboxNote
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return t0 }, Notifier: fake,
		Post: func(_ context.Context, _ paths.Dirs, _, _ string, n spec.InboxNote) error {
			posted = append(posted, n)
			return nil
		}}
	f := []Finding{HostFinding("host fault: the user lookup fails (error 141); a reboot clears it")}
	for range 3 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(fake.Sent) != 1 || len(posted) != 0 || fake.Sent[0].Title != "acme: host fault" || !strings.Contains(fake.Sent[0].Body, "user lookup fails") {
		t.Fatalf("%d pushed, %d posted: %+v", len(fake.Sent), len(posted), fake.Sent)
	}
	_, _ = Round(context.Background(), "acme", nil, d) // it clears
	if _, err := Round(context.Background(), "acme", f, d); err != nil || len(fake.Sent) != 2 {
		t.Errorf("a fault that came back: %v, %d pushed", err, len(fake.Sent))
	}
}

// An agent the restart bound holds is told to its lead once over any number
// of rounds, and no person is pushed; a hold after another start is a new
// one, told again.
//
// What it costs when this fails: a lead never learns its agent is held, or
// is woken by the same hold every round.
func TestARestartHoldIsToldToTheLeadOnce(t *testing.T) {
	t.Parallel()
	fake := &nfake.Fake{}
	var posted []spec.InboxNote
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return t0 }, Notifier: fake,
		Post: func(_ context.Context, _ paths.Dirs, _, to string, n spec.InboxNote) error {
			if to != "shop-lead" {
				t.Errorf("posted to %s", to)
			}
			posted = append(posted, n)
			return nil
		}}
	why := "not started again: it went down by itself after each of its last 5 starts in 2h0m0s, the last at 01:07Z; skein agent start starts it"
	for i := range 4 {
		last := t0.Add(-time.Hour)
		if i == 3 {
			last = t0.Add(-time.Minute)
		}
		if _, err := Round(context.Background(), "acme", []Finding{HoldFinding("builder-2", "shop-lead", why, &last)}, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 2 || !strings.Contains(posted[0].Text, "skein agent start starts it") || len(fake.Sent) != 0 {
		t.Errorf("%d posted, %d pushed: %+v %+v", len(posted), len(fake.Sent), posted, fake.Sent)
	}
	if got := RestartFinding("hub", "operator", "x", t0); got.Lead != "" || !got.Operator {
		t.Errorf("the operator is told as a lead, or not told: %+v", got)
	}
	if got := HoldFinding("builder-2", "shop-lead", "x", nil); got.Kind != Outside {
		t.Errorf("a hold with no last start is the outside hold, and: %+v", got)
	}
}

// A start, a resume or a wake has not reported a hook event yet: the watch
// gives it the time a start takes, asks to be run when that ends, and then
// tells a hook that never fired.
//
// What it costs when this fails: a lead is told a seat's hook is not firing
// while the seat is only starting.
func TestAHookHasAStartsTimeToFire(t *testing.T) {
	t.Parallel()
	w := builder
	w.State = contract.Working
	w.Session, w.Started = "s1", t0
	due := t0.Add(observed.BootGrace)
	if f := Assess(w, nil, due.Add(-time.Second), Defaults); len(f) != 0 {
		t.Errorf("just started: %+v, want no finding", f)
	}
	if c := Clocks(w, nil, t0, Defaults); !slices.ContainsFunc(c, func(c spec.Clocked) bool { return c.Ref == "hook" && c.At.Equal(due) }) {
		t.Errorf("no round asked for when the time ends: %+v", c)
	}
	if f := Assess(w, nil, due, Defaults); len(f) != 1 || f[0].Kind != HookSilent {
		t.Errorf("a hook that never fired: %+v, want HookSilent", f)
	}
	first := []spec.SpoolEvent{ev(0, spec.SpoolSessionStart, nil)}
	if c := Clocks(w, first, t0, Defaults); slices.ContainsFunc(c, func(c spec.Clocked) bool { return c.Ref == "hook" }) {
		t.Errorf("a round asked for though its hook fired: %+v", c)
	}
}
