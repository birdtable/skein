package hooks_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// msgWorld is the acme roster as hub, a spool that records and no session
// running: every binding is absent, so every teammate is down.
type msgWorld struct {
	d      hooks.Deps
	events []event.Event
}

func newMsgWorld(t *testing.T) *msgWorld {
	t.Helper()
	tr, err := rostertree.Load(rostertree.Paths{Roster: fixtures.Roster("acme"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	w := &msgWorld{}
	w.d = hooks.Deps{
		Ctx:    t.Context(),
		Env:    hooks.Env{Project: "acme", Agent: "hub"},
		Dirs:   paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)},
		Now:    func() time.Time { return time.Date(2026, 12, 6, 2, 14, 0, 0, time.UTC) },
		Load:   func(string) (*hooks.Project, error) { return &hooks.Project{Tree: tr}, nil },
		Sends:  &contract.Kept{},
		Bound:  func(paths.Dirs, string, string) (bound.Binding, error) { return bound.Binding{}, bound.ErrNone },
		Holds:  func(context.Context, string) (map[string]plan.Stop, error) { return nil, nil },
		Record: func(_ paths.Dirs, e event.Event) error { w.events = append(w.events, e); return nil },
	}
	return w
}

func send(to, text string) spec.Event {
	return spec.Event{Kind: hooks.EvPreToolUse, Tool: hooks.ToolSend, ToolUse: "tu1", Send: spec.Send{To: to, Message: text}}
}

func (w *msgWorld) kinds() []string {
	var k []string
	for _, e := range w.events {
		k = append(k, e.Kind)
	}
	return k
}

// A message to an asleep teammate is denied and held: the inbox note and
// the sent line are the ones skein agent send writes, and the line is what wakes
// the agent. A message to a teammate that runs goes through as sent, and
// the sixth to one receiver says "batch it".
//
// What it costs when this fails: a lead's ticket to an asleep builder goes
// nowhere and the night stalls on it, or an agent's acks fill a lead's
// context.
func TestMessages(t *testing.T) {
	t.Parallel()
	t.Run("asleep", func(t *testing.T) {
		t.Parallel()
		w := newMsgWorld(t)
		why := hooks.Messages(send("builder-2", "B-1 is yours"), w.d)
		if !strings.HasPrefix(why, "held for builder-2; skein wakes it and delivers this as its first prompt") {
			t.Fatalf("an asleep builder-2: %q", why)
		}
		notes, n, err := inbox.Held(w.d.Dirs, "acme", "builder-2")
		if err != nil || n != 1 || notes[0].From != "hub" || notes[0].Text != "B-1 is yours" || notes[0].ID != "msg-tu1" {
			t.Fatalf("its inbox: %d %+v %v", n, notes, err)
		}
		lines, _, err := ledger.Read(w.d.Dirs, "acme")
		if err != nil || len(lines) != 1 || lines[0].Action != ledger.Sent || lines[0].Agent != "builder-2" || lines[0].By != "hub" {
			t.Fatalf("runs.jsonl: %+v %v", lines, err)
		}
		if k := w.kinds(); len(k) != 2 || k[0] != event.MessageSent || k[1] != event.GuardDecision || w.events[1].Data["guard"] != "held" || w.events[0].Data["held"] != true {
			t.Errorf("recorded: %v", k)
		}
	})
	t.Run("no teammate", func(t *testing.T) {
		t.Parallel()
		w := newMsgWorld(t)
		if why := hooks.Messages(send("nobody", "hi"), w.d); why != "" {
			t.Errorf("a message to no roster agent was held: %q", why)
		}
		if k := w.kinds(); len(k) != 1 || k[0] != event.MessageSent || w.events[0].Data["sent"] != true {
			t.Errorf("recorded: %v", k)
		}
	})
	t.Run("rate", func(t *testing.T) {
		t.Parallel()
		w := newMsgWorld(t)
		for i := range roster.DefaultMessageMax {
			if why := hooks.Messages(send("nobody", "ack "+strconv.Itoa(i)), w.d); why != "" {
				t.Fatalf("message %d was denied: %q", i, why)
			}
		}
		why := hooks.Messages(send("nobody", "one more"), w.d)
		if !strings.HasPrefix(why, "batch it: one message per checkpoint") {
			t.Fatalf("over the limit: %q", why)
		}
		last := w.events[len(w.events)-1]
		if last.Kind != event.GuardDecision || last.Data["guard"] != "messages" {
			t.Errorf("the deny is recorded as %s %v", last.Kind, last.Data)
		}
	})
	t.Run("another tool", func(t *testing.T) {
		t.Parallel()
		w := newMsgWorld(t)
		if why := hooks.Messages(spec.Event{Tool: hooks.ToolBash, Command: "ls"}, w.d); why != "" || len(w.events) != 0 {
			t.Errorf("a Bash call: %q %v", why, w.kinds())
		}
	})
}

// message.sent carries the message text redacted and clipped to 2,000
// characters, never the whole of it and never a secret in it.
//
// What it costs when this fails: a token typed into a message lands in the
// spool, or one long brief fills the spool's line.
func TestAMessageIsRedactedAndClipped(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	secret := "ghp_" + strings.Repeat("a1B2c3D4e5", 4)
	hooks.Messages(send("nobody", "use "+secret+" to push"), w.d)
	text, _ := w.events[0].Data["text"].(string)
	if strings.Contains(text, secret) || !strings.HasPrefix(text, "use ") {
		t.Errorf("the secret was kept: %q", text)
	}
	hooks.Messages(send("nobody", strings.Repeat("x", 3*hooks.MessageText)), w.d)
	long, _ := w.events[1].Data["text"].(string)
	if len(long) > hooks.MessageText+len("…") || !strings.HasSuffix(long, "…") {
		t.Errorf("the text kept %d bytes", len(long))
	}
}

// Past message_max a message to a report that runs is not lost: it joins the
// notes in the report's inbox, which skein delivers together, and the sender
// is told so. At message_ceiling the next is refused and nothing is held, so
// a sender in a loop still stops.
//
// What it costs when this fails: a lead's verdict, sent in a burst with a
// re-cover and a queue change, is refused, and the report never hears it
// unless the lead sees the refusal and sends it again later.
func TestPastTheLimitAMessageJoinsTheInbox(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	pid := 4242
	w.d.Bound = func(_ paths.Dirs, _, agent string) (bound.Binding, error) {
		if agent != "builder-2" {
			return bound.Binding{}, bound.ErrNone
		}
		return bound.Binding{Project: "acme", Agent: agent, PID: &pid, PIDStart: "Tue Oct 21 09:00:00 2026"}, nil
	}
	w.d.Alive = func(int, string) spec.Tri { return spec.Yes }
	msg := func(i int) spec.Event {
		e := send("builder-2", "note "+strconv.Itoa(i))
		e.ToolUse = "tu" + strconv.Itoa(i)
		return e
	}
	for i := range roster.DefaultMessageMax {
		if why := hooks.Messages(msg(i), w.d); why != "" {
			t.Fatalf("message %d to a running builder-2 was held: %q", i, why)
		}
	}
	held := 0
	for i := roster.DefaultMessageMax; i < roster.DefaultMessageCeiling; i++ {
		why := hooks.Messages(msg(i), w.d)
		if !strings.HasPrefix(why, "held for builder-2: you are past message_max to it in the window") || !strings.Contains(why, "msg-tu"+strconv.Itoa(i)) {
			t.Fatalf("message %d, past the limit: %q", i, why)
		}
		held++
	}
	notes, _, err := inbox.Held(w.d.Dirs, "acme", "builder-2")
	if err != nil || len(notes) != held || notes[0].Text != "note 6" || notes[len(notes)-1].Text != "note 29" || notes[0].From != "hub" {
		t.Fatalf("builder-2's inbox holds %d of %d: %+v %v", len(notes), held, notes, err)
	}
	if last := w.events[len(w.events)-1]; last.Kind != event.GuardDecision || last.Data["guard"] != "digest" {
		t.Errorf("the hold is recorded as %s %v", last.Kind, last.Data)
	}
	why := hooks.Messages(msg(roster.DefaultMessageCeiling), w.d)
	if !strings.HasPrefix(why, "stopped: you sent builder-2 30 messages in the last 10m0s, and 30 is the ceiling") {
		t.Fatalf("at the ceiling: %q", why)
	}
	if after, _, _ := inbox.Held(w.d.Dirs, "acme", "builder-2"); len(after) != held {
		t.Errorf("a message at the ceiling was held: %d notes", len(after))
	}
}

// The line a sender reads when its message is held past message_max says
// where the message went and what to do, in these words, and names how to
// take it back by the id the note has: it names no time, since the held
// notes are delivered together at the receiver's next delivery, whenever
// that is.
//
// What it costs when this fails: the sender reads a different promise than
// the one skein keeps, sends the message again and the agent gets it twice.
func TestThePastTheLimitLineSaysWhereTheMessageWentAndHowToTakeItBack(t *testing.T) {
	t.Parallel()
	w := newMsgWorld(t)
	pid := 4242
	w.d.Bound = func(_ paths.Dirs, _, agent string) (bound.Binding, error) {
		if agent != "builder-2" {
			return bound.Binding{}, bound.ErrNone
		}
		return bound.Binding{Project: "acme", Agent: agent, PID: &pid, PIDStart: "Tue Oct 21 09:00:00 2026"}, nil
	}
	w.d.Alive = func(int, string) spec.Tri { return spec.Yes }
	var why string
	for i := 0; i <= roster.DefaultMessageMax; i++ {
		e := send("builder-2", "note "+strconv.Itoa(i))
		e.ToolUse = "tu" + strconv.Itoa(i)
		why = hooks.Messages(e, w.d)
	}
	want := "held for builder-2: you are past message_max to it in the window, so this joins the notes waiting in its inbox, " +
		"which skein delivers together as one at its next delivery. Nothing is lost; still, batch what comes next into one message at your next checkpoint. " +
		"It is msg-tu" + strconv.Itoa(roster.DefaultMessageMax) + ": "
	if !strings.HasPrefix(why, want) || !strings.Contains(why, "--withdraw msg-tu"+strconv.Itoa(roster.DefaultMessageMax)+" --apply takes it back while it is held") {
		t.Errorf("the line is %q, want it to start %q and say how to take it back", why, want)
	}
}
