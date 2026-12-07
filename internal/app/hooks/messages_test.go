package hooks_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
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
	events []spool.Event
}

func newMsgWorld(t *testing.T) *msgWorld {
	t.Helper()
	tr, err := config.Load(config.Paths{Roster: fixtures.Roster("acme"), Machine: fixtures.Machine()})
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
		Holds:  func(string) (map[string]plan.Stop, error) { return nil, nil },
		Record: func(_ paths.Dirs, e spool.Event) error { w.events = append(w.events, e); return nil },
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
// the sent line are the ones skein send writes, and the line is what wakes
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
		if k := w.kinds(); len(k) != 2 || k[0] != spool.MessageSent || k[1] != spool.GuardDecision || w.events[1].Data["guard"] != "held" || w.events[0].Data["held"] != true {
			t.Errorf("recorded: %v", k)
		}
	})
	t.Run("no teammate", func(t *testing.T) {
		t.Parallel()
		w := newMsgWorld(t)
		if why := hooks.Messages(send("nobody", "hi"), w.d); why != "" {
			t.Errorf("a message to no roster agent was held: %q", why)
		}
		if k := w.kinds(); len(k) != 1 || k[0] != spool.MessageSent || w.events[0].Data["sent"] != true {
			t.Errorf("recorded: %v", k)
		}
	})
	t.Run("rate", func(t *testing.T) {
		t.Parallel()
		w := newMsgWorld(t)
		for i := range config.DefaultMessageMax {
			if why := hooks.Messages(send("nobody", "ack "+strconv.Itoa(i)), w.d); why != "" {
				t.Fatalf("message %d was denied: %q", i, why)
			}
		}
		why := hooks.Messages(send("nobody", "one more"), w.d)
		if !strings.HasPrefix(why, "batch it: one message per checkpoint") {
			t.Fatalf("over the limit: %q", why)
		}
		last := w.events[len(w.events)-1]
		if last.Kind != spool.GuardDecision || last.Data["guard"] != "messages" {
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
