package hooks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/facts/event"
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
	events []event.Event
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
		Record:   func(_ paths.Dirs, e event.Event) error { w.events = append(w.events, e); return nil },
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

// In an unattended state, the hub's question (the ask list names it, and
// it reports to no one) is recorded, not asked: refused with the recorded
// words, so it goes on, and written as one guard.decision line, decision
// record, carrying the question's text and its tool call, which the notice
// round tells from. A builder the list leaves out is refused as before. A
// question that cannot be written, a record that fails or none wired, is let
// through, so it waits for a person; and a state whose ask_mode is block
// lets the hub's question wait.
//
// What it costs when this fails: the hub asks the operator at night and the
// whole run waits at its dialog, or a question is refused
// and kept nowhere, so nobody ever answers it.
func TestAQuestionFromTheTopOfTheChainIsRecordedAndTheAgentGoesOn(t *testing.T) {
	t.Parallel()
	q := spec.Event{Kind: EvPreToolUse, Tool: "AskUserQuestion", ToolUse: "toolu_1",
		Raw: []byte(`{"tool_input":{"questions":[{"question":"Cut v0.4 tonight?","options":[{"label":"yes"}]},{"question":"Which\n drain?"}]}}`)}
	w := newGuardWorld(t, "hub", pausedFile)
	r := Ask(q, nil, w.d)
	if !strings.HasPrefix(r.Deny, brief.Recorded) {
		t.Errorf("the hub's question was not recorded and refused: %q", r.Deny)
	}
	if len(w.events) != 1 {
		t.Fatalf("the recorded question wrote %d lines, want 1: %+v", len(w.events), w.events)
	}
	e := w.events[0]
	if e.Kind != event.GuardDecision || e.Data["decision"] != spec.GuardRecord || e.Data["guard"] != spec.GuardAskName ||
		e.Data[spec.KeyQuestion] != "Cut v0.4 tonight? / Which drain?" || e.Data[spec.KeyUseID] != "toolu_1" {
		t.Errorf("the recorded question's line: %+v", e)
	}

	b := newGuardWorld(t, "builder-2", pausedFile)
	if r := Ask(q, nil, b.d); !strings.HasPrefix(r.Deny, brief.Unattended) || len(b.events) != 1 || b.events[0].Data["decision"] != "deny" {
		t.Errorf("a builder the ask list leaves out: %q, %+v", r.Deny, b.events)
	}

	fails := newGuardWorld(t, "hub", pausedFile)
	fails.d.Record = func(paths.Dirs, event.Event) error { return errors.New("the engine is not up") }
	if r := Ask(q, nil, fails.d); r.Deny != "" {
		t.Errorf("a question that could not be recorded was refused, kept nowhere: %q", r.Deny)
	}
	none := newGuardWorld(t, "hub", pausedFile)
	none.d.Record = nil
	if r := Ask(q, nil, none.d); r.Deny != "" {
		t.Errorf("a question with no record wired was refused, kept nowhere: %q", r.Deny)
	}

	block := newGuardWorld(t, "hub", pausedFile)
	p, err := block.d.Load("acme")
	if err != nil {
		t.Fatal(err)
	}
	rules := p.Tree.Formation.Phases["paused"]
	rules.AskMode = formation.AskBlock
	p.Tree.Formation.Phases = map[string]formation.PhaseRules{"paused": rules, "building": p.Tree.Formation.Phases["building"]}
	block.d.Load = func(string) (*Project, error) { return p, nil }
	if r := Ask(q, nil, block.d); r.Deny != "" || len(block.events) != 1 || block.events[0].Data["decision"] != "allow" {
		t.Errorf("ask_mode block: the hub's question did not wait: %q, %+v", r.Deny, block.events)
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
	line := func(w *guardWorld) event.Event {
		t.Helper()
		if len(w.events) != 1 || w.events[0].Kind != event.GuardDecision {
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

// A push inside a hold of the phase file is refused with the hold's words
// and its guard.decision line carries the hold's id, which the Engine's
// worker reads to wake the agent once the hold lifts. A hold on a branch reads the
// branch the push names, HEAD as the worktree's, and holds a push whose
// branch can't be read; a push to a branch outside it is the phase's.
//
// What it costs when this fails: a frozen branch takes a push, or a refused
// agent is never woken when the hold lifts and asks about it all night.
func TestAPushInsideAHoldIsRefusedAndItsLineNamesTheHold(t *testing.T) {
	t.Parallel()
	const held = `{"phase":"building","decision":"acme-11","holds":[{"id":"h1a2b3c","scope":"acme/shop","branch":"release/*","owner":"hub","until":"0.5.0 ships","reason":"the hook changes"}]}`
	for _, c := range []struct {
		line, branch string
		refused      bool
	}{
		{"git push origin release/v1", "", true},
		{"git push origin HEAD:refs/heads/release/v2", "", true},
		{"git push -u origin HEAD", "release/v3", true},
		{"git push", "release/v3", true},
		{"git push", "", true},
		{"git push --all", "main", true},
		{"git push origin main", "", false},
		{"git push -u origin HEAD", "push-hold", false},
	} {
		w := newGuardWorld(t, "builder-2", held)
		w.d.Branch = func(context.Context, string) string { return c.branch }
		r := Guard(GuardGate, bashEvent(c.line), nil, w.d)
		if len(w.events) != 1 {
			t.Fatalf("%q: lines %v", c.line, w.events)
		}
		data := w.events[0].Data
		if !c.refused {
			if r.Deny != "" || data[spec.KeyHold] != nil {
				t.Errorf("%q on %q: refused %q, line %v", c.line, c.branch, r.Deny, data)
			}
			continue
		}
		if !strings.Contains(r.Deny, "held by hub until 0.5.0 ships: the hook changes (hold h1a2b3c)") || data[spec.KeyHold] != "h1a2b3c" || data["decision"] != "deny" {
			t.Errorf("%q on %q: refused %q, line %v", c.line, c.branch, r.Deny, data)
		}
	}
}
