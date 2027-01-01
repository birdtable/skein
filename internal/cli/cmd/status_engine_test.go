package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
)

// engineReads is a skein-engine's read of the test's own: the rows it
// holds, or why it does not answer.
type engineReads struct {
	rows    []spec.AgentState
	hooks   []spec.LastHook
	events  []spec.SpoolEvent
	notices []spec.Notice
	err     error
}

func (e engineReads) Contexts(_ context.Context, q spec.ContextsAsk) ([]spec.ContextReading, error) {
	if e.err != nil {
		return nil, e.err
	}
	out := make([]spec.ContextReading, 0, len(q.Agents))
	for _, a := range q.Agents {
		out = append(out, transcript.ContextOf(q.Homes, a, q.At)) //nolint:contextcheck // the Engine's reader, as its door calls it, per ask and bound by the reader's own limits
	}
	return out, nil
}

func (e engineReads) OpenNotices(context.Context, string) ([]spec.Notice, error) {
	return e.notices, e.err
}

func (e engineReads) EventsOfKind(context.Context, string, string, time.Time, time.Time) ([]spec.SpoolEvent, error) {
	return e.events, e.err
}

func (e engineReads) AgentStates(_ context.Context, project string) ([]spec.AgentState, error) {
	var out []spec.AgentState
	for _, r := range e.rows {
		if r.Project == project {
			out = append(out, r)
		}
	}
	return out, e.err
}

// status carries the row skein-engine holds of each agent of a fleet on
// its list, in --json, beside the agent's state, which it leaves as the
// runtime said; an Engine that does not answer is one line of unread,
// naming why, with every state read as before; a fleet not on the list
// asks nothing and has nothing unread.
//
// What it costs when this fails: status shows nothing of what the Engine
// knows, or reads a down Engine as no agent running, or nags about an
// Engine for a fleet that never used one.
func TestStatusCarriesTheEnginesRowBesideTheState(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	reads := engineReads{rows: []spec.AgentState{{Project: "acme", Agent: "builder", Machine: "box", State: spec.AgentParked,
		Launcher: "tmux", Since: at, Seen: at.Add(time.Minute)}}}
	swap(t, &EngineReads, func(string) spec.EngineReads { return reads })
	read := func(what string) StatusReport {
		t.Helper()
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("%s: status ended %d", what, code)
		}
		return r
	}

	r := read("a fleet not on the Engine's list")
	for _, a := range r.Agents {
		if a.Engine != nil {
			t.Errorf("a fleet not on the list has %s's Engine row %+v", a.Name, a.Engine)
		}
	}
	if u := strings.Join(r.Unread, "\n"); strings.Contains(u, spec.EngineTitle) {
		t.Errorf("a fleet not on the list says the Engine is unread: %s", u)
	}

	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	r = read("a fleet on the Engine's list")
	for _, a := range r.Agents {
		switch {
		case a.Name == "builder" && (a.Engine == nil || a.Engine.State != spec.AgentParked || a.Engine.Source != "engine" ||
			a.Engine.Machine != "box" || !a.Engine.Seen.Equal(at.Add(time.Minute))):
			t.Errorf("builder's Engine row: %+v", a.Engine)
		case a.Name == "builder" && a.State == spec.AgentParked:
			t.Errorf("the Engine's row replaced builder's state: %s", a.State)
		case a.Name == "hub" && a.Engine != nil:
			t.Errorf("hub, which the Engine holds no row of, has %+v", a.Engine)
		}
	}
	out, _ := capture(t, func() int { return printJSON(r) })
	if flat := strings.Join(strings.Fields(out), ""); !strings.Contains(flat, `"engine":{"state":"parked","machine":"box","since":"2026-12-07T09:00:00Z","seen":"2026-12-07T09:01:00Z","source":"engine"}`) {
		t.Errorf("--json lacks builder's Engine row:\n%s", out)
	}

	reads.err, reads.rows = spec.ErrEngineDown, nil
	r = read("an Engine that does not answer")
	u := strings.Join(r.Unread, "\n")
	if !strings.Contains(u, "Skein Engine did not answer: "+spec.ErrEngineDown.Error()) || !strings.Contains(u, "states are read from hooks, the list and the records as before") {
		t.Errorf("an Engine down is not said unread: %q", r.Unread)
	}
	for _, a := range r.Agents {
		if a.Engine != nil || a.State == "" {
			t.Errorf("with the Engine down, %s: state %q, Engine %+v", a.Name, a.State, a.Engine)
		}
	}
}

// A refusal skein-engine's rows hold is counted in status's denied, for a
// fleet the Engine does not own but has a database of, as for one on its
// list, and in none for a fleet with neither; an Engine that does not answer
// counts nothing and says so.
//
// What it costs when this fails: an agent the Engine refused all day reads
// as one nothing was refused.
func TestStatusCountsARefusalOnlyTheEngineHolds(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	reads := engineReads{events: []spec.SpoolEvent{{ID: "q.guard.decision.1", TS: fleetNow(), Project: "acme", Agent: "builder",
		Kind: event.GuardDecision, Src: "hook", Data: map[string]any{"rule": "no-force", "decision": "deny"}}}}
	swap(t, &EngineReads, func(string) spec.EngineReads { return reads })
	var unread string
	denied := func() string {
		t.Helper()
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("status ended %d", code)
		}
		unread = strings.Join(r.Unread, "\n")
		var out []string
		for _, a := range r.Agents {
			for _, d := range a.Denied {
				out = append(out, fmt.Sprintf("%s %s %d", a.Name, d.Rule, d.Count))
			}
		}
		return strings.Join(out, "; ")
	}
	if got := denied(); got != "" {
		t.Errorf("a fleet with no database and not on the list counts %q", got)
	}
	db, err := envDirs(t).FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(db), 0o700), os.WriteFile(db, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if got := denied(); got != "builder no-force 1" {
		t.Errorf("a fleet the Engine does not own counts %q, want builder's one refusal", got)
	}
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	if got := denied(); got != "builder no-force 1" {
		t.Errorf("a fleet on the list counts %q, want builder's one refusal", got)
	}
	reads.err = spec.ErrEngineDown
	if got := denied(); got != "" || !strings.Contains(unread, "today's refusals: Skein Engine's event rows: "+spec.ErrEngineDown.Error()) {
		t.Errorf("with the Engine down, counted %q and unread %q", got, unread)
	}
}

func (e engineReads) LastHooks(context.Context, spec.LastHooksAsk) ([]spec.LastHook, error) {
	return e.hooks, e.err
}

// With sessions to read and an Engine that does not answer, status and the
// plan each say once that the hook events are unread, why, and what the
// states are read from instead, for a fleet on the Engine's list or not.
//
// What it costs when this fails: a person reads states made without the
// hook events as if they were made with them.
func TestStatusAndThePlanSayOnceThatHookEventsAreUnread(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.session(t, map[string]string{"builder": "idle"})
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{err: spec.ErrEngineDown} })
	want := "Skein Engine did not answer: " + spec.ErrEngineDown.Error() + "; the hook events are unread, so states are read from the runtime's session list and records"
	check := func(what string) {
		t.Helper()
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if u := strings.Join(r.Unread, "\n"); code != 0 || strings.Count(u, "did not answer") != 1 || !strings.Contains(u, want) {
			t.Errorf("%s: status ended %d, unread %q", what, code, r.Unread)
		}
		out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
		if flat := strings.Join(strings.Fields(out), " "); strings.Count(flat, "Skein Engine did not answer") != 1 || !strings.Contains(flat, "the hook events are unread") {
			t.Errorf("%s: the plan does not say it once:\n%s", what, out)
		}
	}
	check("a fleet not on the Engine's list")
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	check("a fleet on the Engine's list")
}

// The morning report counts a refusal only skein-engine's rows hold.
//
// What it costs when this fails: the report of a night says nothing was
// refused once the spool's files no longer hold it.
func TestTheReportCountsARefusalOnlyTheEngineHolds(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	reads := engineReads{events: []spec.SpoolEvent{{ID: "q.guard.decision.2", TS: time.Now().Add(-time.Minute), Project: "acme", Agent: "builder",
		Kind: event.GuardDecision, Src: "hook", Data: map[string]any{"guard": "gate", "decision": "deny"}}}}
	swap(t, &EngineReads, func(string) spec.EngineReads { return reads })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return MorningReport(envDirs(t), ReportOptions{File: p.file, Since: "12h"}) })
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	says(t, "the report", out, "gate, builder: 1 refusal")
}

// What it costs when this fails: status asks nothing of the held starts, and
// an agent the Host holds reads as it did before.
func TestStatusSaysAHeldStartIsQueued(t *testing.T) { //nolint:paralleltest // serial: it swaps the Engine's wiring
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	q := &heldfake.Queue{}
	if err := q.HoldStart(t.Context(), spec.HostQueued{Project: "acme", Machine: agentrows.Machine(), Agent: "builder",
		WaitsFor: spec.WaitsForMemory, Reason: "too little memory"}); err != nil {
		t.Fatal(err)
	}
	swap(t, &EngineHostQueue, func(string) spec.EngineHostQueue { return q })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	app, err := machineReaderConfig(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := app.HeldStarts(t.Context(), "acme"); err != nil || len(rows) != 1 || rows[0].Agent != "builder" {
		t.Errorf("the app's reader is handed %+v, %v", rows, err)
	}
	q.Down = errors.New("no socket")
	if _, err := app.HeldStarts(t.Context(), "acme"); err == nil {
		t.Error("an Engine that does not answer reads to the app as no held start")
	}
	if rows, err := app.HeldStarts(t.Context(), "tidy"); err != nil || rows != nil {
		t.Errorf("a fleet not on the Engine's list was asked for: %+v, %v", rows, err)
	}
	q.Down = nil
	r, code := ReadStatus(t.Context(), envDirs(t), p.file)
	if code != 0 {
		t.Fatalf("status ended %d", code)
	}
	for _, a := range r.Agents {
		if held := a.Name == "builder"; held != (a.State == "queued" && a.Why == "queued: too little memory") {
			t.Errorf("%s reads %q, %q", a.Name, a.State, a.Why)
		}
	}
}

// An agent a fleet's stop found off, with no hold of its own, is still said
// down since its row's time.
//
// What it costs when this fails: after a fleet is stood down nobody can tell
// when an agent that fell or ended did.
func TestStatusKeepsDownSinceOfAnAgentAFleetStopFoundOff(t *testing.T) { //nolint:paralleltest // serial: it reads fleetNow and the holds' wiring
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	d, since := envDirs(t), fleetNow().Add(-time.Hour)
	if err := holdsOf(d, "acme").HoldFleet(t.Context(), []string{"builder"}, func(string) bool { return true }, "stop --all", "", fleetNow()); err != nil {
		t.Fatal(err)
	}
	r, code := ReadStatus(t.Context(), d, p.file)
	if code != 0 {
		t.Fatalf("status ended %d", code)
	}
	row := &spec.AgentState{State: spec.AgentStopped, Since: since}
	for i := range r.Agents {
		if a := &r.Agents[i]; a.Name == "builder" {
			a.State, a.Note, a.Engine = string(contract.Exited), "", &EngineAgent{State: row.State, Since: row.Since}
		}
	}
	if err := markAsleep(&roster.Formation{Project: "acme"}, &r); err != nil {
		t.Fatal(err)
	}
	for _, a := range r.Agents {
		if want := "down since " + since.Local().Format("15:04"); a.Name == "builder" && !strings.Contains(a.fact(), want) {
			t.Errorf("%q, want %q in it", a.fact(), want)
		}
	}
}
