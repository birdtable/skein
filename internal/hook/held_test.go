package hook

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// A SendMessage to a roster agent whose session does not run is
// denied and held in its inbox, with a sent line for the watch, whether it
// is named or addressed by the socket of the session it had; one that runs,
// one of no roster, the sender itself and what can't be read go to Claude.
// A person's stop says that nothing wakes it, and who can start it.
//
// What it costs when this fails: a lead's ticket to an asleep builder goes
// nowhere, "not reachable", and the night stalls on it; or a message to a
// running teammate is held when SendMessage would have reached it.
func TestAMessageToATeammateThatIsDownIsHeldForSkeinToWake(t *testing.T) {
	alive := map[int]bool{100: true}
	t.Cleanup(func() { proc.StartOf = proc.Start })
	proc.StartOf = func(pid int) (string, error) {
		switch {
		case pid == 666:
			return "", errors.New("ps: operation not permitted")
		case alive[pid]:
			return "a", nil
		}
		return "", proc.ErrGone
	}
	pid := func(n int) *int { return &n }
	bindings := map[string]state.Binding{
		"builder-2": {PID: pid(100), PIDStart: "a"},
		"shop-lead": {PID: pid(200), PIDStart: "a"},
	}
	holds := map[string]plan.Stop{}
	var boundErr error
	x := newFixture(t, "hub", "building")
	x.d.Bound = func(_ paths.Dirs, _, agent string) (state.Binding, error) {
		if boundErr != nil {
			return state.Binding{}, boundErr
		}
		b, ok := bindings[agent]
		if !ok {
			return state.Binding{}, state.ErrNoBinding
		}
		return b, nil
	}
	x.d.Holds = func(context.Context, string) (map[string]plan.Stop, error) { return holds, nil }
	send := func(to string) string {
		t.Helper()
		x.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_use_id":"tu1","tool_input":{"to":"`+to+`","message":"B-1 is yours"}}`)
		return denied(t, x)
	}

	if r := send("builder-2"); r != "" {
		t.Fatalf("a running builder-2: %q", r)
	}
	for _, to := range []string{"nobody", "hub", "uds:/tmp/cc-socks/100.sock", "uds:/tmp/cc-socks/999.sock", "uds:/tmp/cc-socks/666.sock"} {
		if r := send(to); r != "" {
			t.Errorf("%s was held: %q", to, r)
		}
	}

	alive[100] = false
	x.events = nil
	r := send("builder-2")
	if !strings.HasPrefix(r, "held for builder-2; skein wakes it and delivers this as its first prompt") {
		t.Fatalf("an asleep builder-2: %q", r)
	}
	notes, n, err := inbox.Held(x.d.Dirs, "acme", "builder-2")
	if err != nil || n != 1 || notes[0].From != "hub" || notes[0].Text != "B-1 is yours" || notes[0].ID != "msg-tu1" {
		t.Fatalf("its inbox: %d %+v %v", n, notes, err)
	}
	lines, _, err := ledger.Read(x.d.Dirs, "acme")
	if err != nil || len(lines) != 1 || lines[0].Action != ledger.Sent || lines[0].Agent != "builder-2" || lines[0].By != "hub" {
		t.Fatalf("runs.jsonl: %+v %v", lines, err)
	}
	if k := x.kinds(); len(k) != 3 || k[1] != spec.SpoolMessageSent || k[2] != spec.SpoolGuardDecision || x.events[2].Data[keyGuard] != "held" || x.events[1].Data["held"] != true || x.events[1].Data["sent"] != false {
		t.Errorf("recorded: %v %+v", k, x.events[1].Data)
	}

	// The socket of the session builder-2 had, now ended.
	if r := send("uds:/tmp/cc-socks/100.sock"); !strings.HasPrefix(r, "held for builder-2;") {
		t.Errorf("by its old socket: %q", r)
	}
	// e2e has never started, or waits in the queue.
	if r := send("e2e"); !strings.HasPrefix(r, "held for e2e;") {
		t.Errorf("e2e, never started: %q", r)
	}
	holds["e2e"] = plan.Stop{By: "sleep", Reason: plan.Asleep}
	if r := send("e2e"); !strings.HasPrefix(r, "held for e2e; skein wakes it") {
		t.Errorf("e2e, asleep: %q", r)
	}
	holds["shop-lead"] = plan.Stop{By: "stop --team shop"}
	if r := send("shop-lead"); !strings.Contains(r, "held for shop-lead, which a person stopped (skein agent stop --team shop") || !strings.Contains(r, "until skein agent start shop-lead --apply") {
		t.Errorf("shop-lead, stopped: %q", r)
	}

	// What it can't read lets the message go, and says so.
	boundErr = errors.New("binding.json: permission denied")
	x.events = nil
	if r := send("builder-2"); r != "" {
		t.Errorf("an unread binding held it: %q", r)
	}
	if k := x.kinds(); len(k) < 2 || k[1] != spec.SpoolGuardUnread {
		t.Errorf("no guard.unread: %v", k)
	}
	boundErr = nil
	bindings["builder-2"] = state.Binding{PID: pid(666)}
	if r := send("builder-2"); r != "" {
		t.Errorf("a process it could not read held it: %q", r)
	}
	bindings["builder-2"] = state.Binding{}
	if r := send("builder-2"); r != "" {
		t.Errorf("a binding with no pid held it: %q", r)
	}
}

// A held message over a note's limit is kept whole, and the woken
// agent is handed a pointer to it, not the first 1,000 characters.
//
// What it costs when this fails: a lead's seven musts reach the builder cut
// at the fourth, and the rest of the brief is lost.
func TestALongHeldMessageIsKeptWholeBehindAPointer(t *testing.T) {
	x := newFixture(t, "hub", "building")
	x.d.Bound = func(_ paths.Dirs, _, _ string) (state.Binding, error) { return state.Binding{}, state.ErrNoBinding }
	x.d.Holds = func(context.Context, string) (map[string]plan.Stop, error) { return map[string]plan.Stop{}, nil }
	body := "Seven musts.\n" + strings.Repeat("é must be done, in full. ", 120)
	msg, _ := json.Marshal(body)
	x.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_use_id":"tu1","tool_input":{"to":"builder-2","message":`+string(msg)+`}}`)
	r := denied(t, x)
	notes, n, err := inbox.Held(x.d.Dirs, "acme", "builder-2")
	if err != nil || n != 1 {
		t.Fatalf("its inbox: %d %+v %v", n, notes, err)
	}
	path, err := inbox.BodyPath(x.d.Dirs, "acme", "builder-2", inbox.BodyID(body))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notes[0].Text, path) || !strings.HasPrefix(notes[0].Text, "Seven musts.") || len(notes[0].Text) > inbox.MaxText {
		t.Errorf("the note is not a pointer to %s: %q", path, notes[0].Text)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != body {
		t.Errorf("the kept body: %d bytes, %v; want %d", len(got), err, len(body))
	}
	if !strings.Contains(r, "kept whole in "+path) || strings.Contains(r, "cut") {
		t.Errorf("the hold message: %q", r)
	}
}

// A message held for a down teammate carries the ticket it names and
// that ticket's state, and a newer message from the same sender about the
// same ticket replaces the held one, with a dropped line; a ticket that
// cannot be read holds the message all the same.
//
// What it costs when this fails: a lead's "do 62" and its later "62 is
// deferred" both reach the builder, in that order, and it builds 62.
func TestANewerHeldMessageOnTheSameTicketReplacesTheOlderOne(t *testing.T) {
	x := newFixture(t, "hub", "building")
	x.d.Bound = func(_ paths.Dirs, _, _ string) (state.Binding, error) { return state.Binding{}, state.ErrNoBinding }
	x.d.Holds = func(context.Context, string) (map[string]plan.Stop, error) { return map[string]plan.Stop{}, nil }
	unread := true
	x.d.Ticket = func(context.Context, string) (string, error) {
		if unread {
			return "", errors.New("gh: no network")
		}
		return "open|v0.2.1", nil
	}
	send := func(id, msg string) {
		t.Helper()
		x.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_use_id":"`+id+`","tool_input":{"to":"builder-2","message":"`+msg+`"}}`)
		if r := denied(t, x); !strings.HasPrefix(r, "held for builder-2;") || !strings.Contains(r, "--withdraw msg-"+id) {
			t.Fatalf("%s: %q", id, r)
		}
	}
	send("tu1", "Do https://github.com/acme/shop/issues/62")
	unread = false
	send("tu2", "Do https://github.com/acme/shop/issues/63")
	send("tu3", "Hold https://github.com/acme/shop/issues/62: deferred")

	notes, _, err := inbox.Held(x.d.Dirs, "acme", "builder-2")
	if err != nil || len(notes) != 2 || notes[0].ID != "msg-tu2" || notes[1].ID != "msg-tu3" {
		t.Fatalf("held after the replacement: %+v %v", notes, err)
	}
	if notes[0].Ticket != "acme/shop#63" || notes[0].Seen != "open|v0.2.1" {
		t.Errorf("the note carries %q seen %q", notes[0].Ticket, notes[0].Seen)
	}
	lines, _, _ := ledger.Read(x.d.Dirs, "acme")
	var gone []string
	for _, l := range lines {
		if l.Action == ledger.Dropped {
			gone = append(gone, l.Ticket+" "+l.Reason)
		}
	}
	if len(gone) != 1 || !strings.Contains(gone[0], "acme/shop#62") || !strings.Contains(gone[0], "msg-tu1") || !strings.Contains(gone[0], "msg-tu3") {
		t.Errorf("dropped lines: %q", gone)
	}
}

// focusOn sends agent's typed /skein:focus 1h now, as
// its prompt hook records it, so talk reads the window open.
func focusOn(t *testing.T, agent string) {
	t.Helper()
	if err := book.Append(fixtureDirs(), spec.SpoolEvent{TS: time.Now(), Project: "acme", Agent: agent, Kind: spec.SpoolTurnStart, Src: "claude", Data: map[string]any{"head": "/skein:focus 1h"}}); err != nil {
		t.Fatal(err)
	}
}

// A SendMessage to a running agent addressed by its socket,
// uds:<dir>/<pid>.sock, resolves to the agent its binding names, as one by
// name does: held with the focus's line while the operator is focused on
// it, delivered when not; a pid that ended still takes the down agent's
// path; a pid no binding names, or one used again by another process, is
// not touched.
//
// What it costs when this fails: a fleet that reaches its lead by socket,
// its most common path, cuts into the operator's talk with it.
func TestAMessageBySocketToARunningAgentKeepsToTheFocus(t *testing.T) {
	alive := map[int]string{100: "a", 300: "b"}
	t.Cleanup(func() { proc.StartOf = proc.Start })
	proc.StartOf = func(pid int) (string, error) {
		if s, ok := alive[pid]; ok {
			return s, nil
		}
		return "", proc.ErrGone
	}
	pid := func(n int) *int { return &n }
	bindings := map[string]state.Binding{
		"builder-2": {PID: pid(100), PIDStart: "a", At: time.Now()},
		"shop-lead": {PID: pid(100), PIDStart: "x", At: time.Now().Add(-time.Hour)}, // a stale binding to 100, ahead of builder-2 in the roster
		"e2e":       {PID: pid(300), PIDStart: "a"},                                 // 300 runs, as another process
	}
	x := newFixture(t, "hub", "building")
	x.d.Now = time.Now
	x.d.Bound = func(_ paths.Dirs, _, agent string) (state.Binding, error) {
		if b, ok := bindings[agent]; ok {
			return b, nil
		}
		return state.Binding{}, state.ErrNoBinding
	}
	x.d.Holds = func(context.Context, string) (map[string]plan.Stop, error) { return map[string]plan.Stop{}, nil }
	send := func(to string) string {
		t.Helper()
		x.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_use_id":"tu-`+to[len(to)-8:]+`","tool_input":{"to":"`+to+`","message":"B-1 is yours"}}`)
		return denied(t, x)
	}

	if r := send("uds:/tmp/cc-socks/100.sock"); r != "" {
		t.Fatalf("a running builder-2, no focus, by socket: %q", r)
	}
	focusOn(t, "builder-2")
	r := send("uds:/tmp/cc-socks/100.sock")
	if !strings.HasPrefix(r, "held for builder-2: with you since ") || !strings.Contains(r, "the operator's focus is not cut by an agent's message") {
		t.Fatalf("a focused builder-2, by socket: %q", r)
	}
	if notes, n, err := inbox.Held(x.d.Dirs, "acme", "builder-2"); err != nil || n != 1 || notes[0].Hold == "" {
		t.Fatalf("its inbox: %d %+v %v", n, notes, err)
	}
	// focused on, the agents whose bindings name a pid not theirs now are
	// not reached by it: their sockets go to SendMessage
	focusOn(t, "shop-lead")
	focusOn(t, "e2e")
	for _, to := range []string{"uds:/tmp/cc-socks/300.sock", "uds:/tmp/cc-socks/999.sock"} {
		if r := send(to); r != "" {
			t.Errorf("%s, no agent's session, was held: %q", to, r)
		}
	}
	delete(alive, 100)
	if r := send("uds:/tmp/cc-socks/100.sock"); !strings.HasPrefix(r, "held for builder-2") {
		t.Errorf("an ended builder-2, by its socket: %q", r)
	}
}

// A message from another session that reaches an agent during a
// focus was held by no skein hook, so it came from where none runs; the
// agent's own prompt hook says so in runs.jsonl, naming the sender. With no
// focus, or for a typed prompt, it writes nothing.
//
// What it costs when this fails: a person's own session cuts into the
// talk, and nothing anywhere says the window was crossed.
func TestAMessageThatReachesAFocusedAgentUnheldIsRecorded(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	x.d.Now = time.Now
	msg := `{"prompt":"<cross-session-message from=\"uds:/tmp/cc-socks/4242.sock\">B-1 is yours</cross-session-message>"}`
	unheld := func() []ledger.Line {
		t.Helper()
		lines, _, _ := ledger.Read(x.d.Dirs, "acme")
		var out []ledger.Line
		for _, l := range lines {
			if l.Action == ledger.WithYou && strings.HasPrefix(l.Reason, ledger.ReachedNote) {
				out = append(out, l)
			}
		}
		return out
	}
	x.run("UserPromptSubmit", "", msg)
	if got := unheld(); len(got) != 0 {
		t.Fatalf("no focus: %+v", got)
	}
	focusOn(t, "builder-2")
	x.run("UserPromptSubmit", "", typed("can you also fix the footer"))
	x.run("UserPromptSubmit", "", msg)
	got := unheld()
	if len(got) != 1 || got[0].Agent != "builder-2" || got[0].By != "uds:/tmp/cc-socks/4242.sock" ||
		!strings.Contains(got[0].Reason, "unheld message from uds:/tmp/cc-socks/4242.sock: with you since ") || !strings.Contains(got[0].Reason, "sent unheld, or sent before the focus began") {
		t.Errorf("runs.jsonl: %+v", got)
	}
}

// The inbox note is posted before the sent line is written: the line is what
// wakes the agent, so a note that cannot be posted leaves no line, and the
// message goes to Claude instead of waking an agent for an empty inbox.
//
// What it costs when this fails: the watch wakes an agent whose first prompt
// is nothing, and the held message is lost.
func TestAHeldNoteThatCannotBePostedLeavesNoSentLine(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "hub", "building")
	x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) { return state.Binding{}, state.ErrNoBinding }
	x.d.Holds = func(context.Context, string) (map[string]plan.Stop, error) { return nil, nil }
	path, err := inbox.Path(x.d.Dirs, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o700); err != nil { // a folder where the inbox file goes: the post fails
		t.Fatal(err)
	}
	x.run("PreToolUse", "", `{"tool_name":"SendMessage","tool_use_id":"tu1","tool_input":{"to":"builder-2","message":"B-1 is yours"}}`)
	if r := denied(t, x); r != "" {
		t.Errorf("an unposted note was held: %q", r)
	}
	if lines, _, err := ledger.Read(x.d.Dirs, "acme"); err != nil || len(lines) != 0 {
		t.Errorf("a sent line with no note behind it: %+v %v", lines, err)
	}
}
