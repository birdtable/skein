package hooks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/phase"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const pausedFile = `{"phase":"paused","since":"2026-10-21","decision":"acme-12","why":"the fleet waits for a ruling"}`

// guardWorld is the acme roster, a phase source and a spool that records.
type guardWorld struct {
	d      Deps
	phase  *phase.Fake
	events []spool.Event
}

func newGuardWorld(t *testing.T, agent, body string) *guardWorld {
	t.Helper()
	tr, err := config.Load(config.Paths{Roster: fixtures.Roster("acme"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	w := &guardWorld{phase: &phase.Fake{Body: []byte(body)}}
	w.d = Deps{
		Ctx:  t.Context(),
		Env:  Env{Project: "acme", Agent: agent},
		Dirs: paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)},
		Now:  func() time.Time { return time.Date(2026, 10, 21, 2, 14, 0, 0, time.UTC) },
		Load: func(string) (*Project, error) { return &Project{Tree: tr}, nil },
		Phase: func(*formation.Formation) (phase.Source, error) {
			return w.phase, nil
		},
		Remote:   func(context.Context, string) (string, error) { return "", errors.New("no origin") },
		Outgoing: func(context.Context, string) ([]string, error) { return nil, nil },
		Record:   func(_ paths.Dirs, e spool.Event) error { w.events = append(w.events, e); return nil },
	}
	return w
}

func bashEvent(line string) spec.Event {
	return spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: line, Cwd: "/work/shop"}
}

// A push in a phase that holds the agent's repo is denied with the gate's
// words, and a phase that could not be read refuses and says so: the hook
// reads the phase as guard.Gate needs it, and never lets a push through on
// what it could not read (R9). The words themselves are domain/guard's.
//
// What it costs when this fails: a paused fleet's code push lands, or a
// fetch that failed lets every push through in silence.
func TestGate(t *testing.T) {
	t.Parallel()
	w := newGuardWorld(t, "builder-2", pausedFile)
	r := Gate(bashEvent("git push -u origin HEAD"), nil, w.d)
	if !strings.Contains(r.Deny, "the phase is paused (acme-12)") {
		t.Errorf("a push in a paused phase: %q", r.Deny)
	}

	un := newGuardWorld(t, "builder-2", "")
	un.phase.Err = errors.New("git fetch: could not read from remote repository")
	r = Gate(bashEvent("git push"), nil, un.d)
	if r.Deny == "" || !strings.Contains(r.Deny, "could not read") {
		t.Errorf("an unreadable phase did not refuse, or did not say so: %q", r.Deny)
	}

	for _, line := range []string{"git status", `gh issue comment 4 --body "git push later"`} {
		c := newGuardWorld(t, "builder-2", pausedFile)
		if r := Gate(bashEvent(line), nil, c.d); r.Deny != "" || c.phase.Calls != 0 || len(c.events) != 0 {
			t.Errorf("%q: denied %q, read the phase %d times, or recorded", line, r.Deny, c.phase.Calls)
		}
	}
	if r := Gate(bashEvent("git push"), errors.New("bad payload"), w.d); r.Deny == "" {
		t.Error("an unreadable payload went through the gate")
	}
}

// The ask guard refuses a question it could not read the phase for, and
// leaves any other tool alone.
//
// What it costs when this fails: a question reaches a person at night
// because the fetch failed, or a tool that is no question is held.
func TestAsk(t *testing.T) {
	t.Parallel()
	q := spec.Event{Kind: EvPreToolUse, Tool: "AskUserQuestion"}
	w := newGuardWorld(t, "builder-2", "")
	w.phase.Err = errors.New("git fetch: could not read from remote repository")
	if r := Ask(q, nil, w.d); !strings.HasPrefix(r.Deny, brief.Unattended) {
		t.Errorf("an unreadable phase let a question through: %q", r.Deny)
	}
	if r := Ask(spec.Event{Tool: ToolBash, Command: "ls"}, nil, w.d); r.Deny != "" {
		t.Errorf("a tool that is no question was refused: %q", r.Deny)
	}
}

// guard.decision lines are written for a deny and for a held call, never
// for a call the guard does not hold, and an unknown guard refuses and is
// recorded under the name it was given. A session skein did not start is
// neither guarded nor recorded (R2).
//
// What it costs when this fails: status counts a refusal that was an allow,
// or the spool says nothing of a push the gate held.
func TestGuardDecisionLines(t *testing.T) {
	t.Parallel()
	line := func(w *guardWorld) spool.Event {
		t.Helper()
		if len(w.events) != 1 || w.events[0].Kind != spool.GuardDecision {
			t.Fatalf("spool lines %v", w.events)
		}
		return w.events[0]
	}
	deny := newGuardWorld(t, "builder-2", pausedFile)
	r := Guard(GuardGate, bashEvent("git push"), nil, deny.d)
	e := line(deny)
	if r.Deny == "" || e.Data["decision"] != "deny" || e.Data["guard"] != GuardGate || e.Data["tool"] != ToolBash || e.Data["reason"] != r.Deny {
		t.Errorf("deny: reply %q, line %v", r.Deny, e.Data)
	}

	held := newGuardWorld(t, "hub", pausedFile)
	held.d.Remote = func(context.Context, string) (string, error) { return "acme/hq", nil }
	r = Guard(GuardGate, bashEvent("git push origin main"), nil, held.d)
	if r.Deny != "" || line(held).Data["decision"] != "allow" {
		t.Errorf("held: reply %q, line %v", r.Deny, held.events)
	}

	none := newGuardWorld(t, "builder-2", pausedFile)
	if r := Guard(GuardGate, bashEvent("ls"), nil, none.d); r.Deny != "" || len(none.events) != 0 {
		t.Errorf("a call the gate does not hold: %q, %v", r.Deny, none.events)
	}

	unknown := newGuardWorld(t, "builder-2", pausedFile)
	r = Guard("nope", bashEvent("ls"), nil, unknown.d)
	if !strings.Contains(r.Deny, `no guard called "nope"`) || line(unknown).Data["guard"] != "nope" || line(unknown).Data["decision"] != "deny" {
		t.Errorf("unknown: reply %q, line %v", r.Deny, unknown.events)
	}

	outside := newGuardWorld(t, "builder-2", pausedFile)
	outside.d.Env = Env{}
	if r := Guard(GuardGate, bashEvent("git push"), nil, outside.d); r.Deny != "" || len(outside.events) != 0 {
		t.Errorf("a session skein did not start was guarded: %q %v", r.Deny, outside.events)
	}
}
