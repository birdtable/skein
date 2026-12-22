package deliver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// fleet is one fleet's inbox, agent_state, messages and host_timers rows,
// in memory, as the inbox and the fleet's writer keep them.
type fleet struct {
	mu       sync.Mutex
	agents   []spec.AgentState
	inbox    map[string][]spec.InboxNote
	nudged   map[string]int
	messages map[string]spec.HostMessage
	timers   map[string]spec.HostTimer
	held     []string // the outbox: each message id, and the machine
	failPost error
}

func newFleet(agents ...spec.AgentState) *fleet {
	return &fleet{agents: agents, inbox: map[string][]spec.InboxNote{}, nudged: map[string]int{},
		messages: map[string]spec.HostMessage{}, timers: map[string]spec.HostTimer{}}
}

func (f *fleet) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPost != nil {
		return f.failPost
	}
	f.inbox[agent] = append(f.inbox[agent], n)
	return nil
}

func (f *fleet) Pending(_, _, agent string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.inbox[agent]), nil
}

func (f *fleet) Nudge(_ context.Context, _, _, agent string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nudged[agent]++
	return nil
}

func (f *fleet) PutMessage(_ context.Context, m spec.HostMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages[m.ID] = m
	return nil
}

func timerKey(project, machine, agent, kind, ref string) string {
	return strings.Join([]string{project, machine, agent, kind, ref}, "/")
}

func (f *fleet) PutHostTimer(_ context.Context, t spec.HostTimer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.timers[timerKey(t.Project, t.Machine, t.Agent, t.Kind, t.Ref)] = t
	return nil
}

func (f *fleet) HostTimers(context.Context, string, string) ([]spec.HostTimer, error) {
	return nil, nil
}

func (f *fleet) DropHostTimer(_ context.Context, project, machine, agent, kind, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.timers, timerKey(project, machine, agent, kind, ref))
	return nil
}

func (f *fleet) HoldMessage(_ context.Context, m spec.HostMessage, machine string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held = append(f.held, m.ID+"@"+machine)
	return nil
}

// epoch is the tests' first moment.
func epoch() time.Time { return time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC) }

// on is a Deliverer of acme on box over f, its clock at now.
func on(f *fleet, now *time.Time) Deliverer {
	return Deliverer{Project: "acme", Machine: "box", State: "/state", Inbox: f, Messages: f, Timers: f, Outbox: f,
		Agents: func(context.Context) ([]spec.AgentState, error) { return f.agents, nil }, Now: func() time.Time { return *now }}
}

func row(agent, machine, state string, seen time.Time) spec.AgentState {
	return spec.AgentState{Project: "acme", Agent: agent, Machine: machine, State: state, Session: agent + "-s", Launcher: "tmux", Since: seen, Seen: seen}
}

// A message for an agent running here goes into its inbox at once, its
// row delivered into its session, with a retry set; one for an agent
// parked or never started here goes into its inbox and is held until its
// next start, with no retry; one for an agent another machine hosts is held
// in the outbox, its inbox untouched.
//
// What it costs when this fails: a message between two agents of one
// machine waits for an Orchestrator, or is called delivered to a session
// that is not there, or lands in an inbox on the wrong machine.
func TestAMessageGoesIntoTheSessionWhereItsAgentRuns(t *testing.T) {
	t.Parallel()
	at := epoch()
	f := newFleet(row("builder-2", "box", spec.AgentRunning, at), row("hub", "box", spec.AgentParked, at),
		row("lead", "box", spec.AgentStopped, at), row("lead", "other", spec.AgentRunning, at.Add(time.Minute)))
	now := at.Add(time.Hour)
	d := on(f, &now)

	m, err := d.Deliver(t.Context(), spec.HostMessage{ID: "m1", From: "hub", To: "builder-2", Text: "take the next ticket"})
	if err != nil || !m.Delivered.Equal(now) || m.Held != "" || m.Session != "builder-2-s" || m.Project != "acme" || m.Machine != "box" {
		t.Fatalf("to a running agent: %+v, %v", m, err)
	}
	if got := f.inbox["builder-2"]; len(got) != 1 || got[0].Text != "take the next ticket" || got[0].From != "hub" {
		t.Errorf("builder-2's inbox: %+v", got)
	}
	if r := f.timers[timerKey("acme", "box", "builder-2", spec.TimerDeliverRetry, "m1")]; !r.FiresAt.Equal(now.Add(Retry)) || f.messages["m1"] != m {
		t.Errorf("its retry %+v, its row %+v", r, f.messages["m1"])
	}

	for _, c := range []struct{ to, held string }{
		{"hub", "hub is parked: its next start delivers it"},
		{"newbie", "newbie has not run on this machine: its first start delivers it"},
	} {
		m, err := d.Deliver(t.Context(), spec.HostMessage{ID: "to-" + c.to, From: "builder-2", To: c.to, Text: "done"})
		if err != nil || m.Held != c.held || !m.Delivered.IsZero() || len(f.inbox[c.to]) != 1 || f.messages[m.ID] != m {
			t.Errorf("to %s: %+v, %v, inbox %+v", c.to, m, err, f.inbox[c.to])
		}
	}

	m, err = d.Deliver(t.Context(), spec.HostMessage{ID: "m3", From: "hub", To: "lead", Text: "review"})
	if err != nil || m.Held != "lead runs on other: held in the outbox until the link is back" || len(f.held) != 1 || f.held[0] != "m3@other" {
		t.Errorf("to an agent on another machine: %+v, %v, outbox %v", m, err, f.held)
	}
	if len(f.inbox["lead"]) != 0 || len(f.timers) != 1 {
		t.Errorf("a message held for another machine went into this one's inbox %+v, or set a retry: %d timers", f.inbox["lead"], len(f.timers))
	}

	d.Outbox = nil
	if _, err := d.Deliver(t.Context(), spec.HostMessage{ID: "m4", From: "hub", To: "lead", Text: "review"}); !errors.Is(err, spec.ErrNoOutbox) {
		t.Errorf("with no outbox: %v, want ErrNoOutbox", err)
	}
	f.failPost = errors.New("disk full")
	if _, err := d.Deliver(t.Context(), spec.HostMessage{ID: "m5", From: "hub", To: "builder-2", Text: "x"}); err == nil || f.messages["m5"].ID != "" {
		t.Errorf("an inbox that takes nothing: %v, row %+v", err, f.messages["m5"])
	}
}

// A delivery retry nudges the hook of a session that still holds notes and
// sets itself again; it is dropped once the inbox is empty, or the agent
// no longer runs here.
//
// What it costs when this fails: a note whose file event the OS dropped
// waits in a running session's inbox until it stops, or a retry nudges
// forever.
func TestADeliveryRetryNudgesUntilTheSessionTakesIt(t *testing.T) {
	t.Parallel()
	at := epoch()
	f := newFleet(row("builder-2", "box", spec.AgentRunning, at))
	now := at
	d := on(f, &now)
	if _, err := d.Deliver(t.Context(), spec.HostMessage{ID: "m1", From: "hub", To: "builder-2", Text: "take the next ticket"}); err != nil {
		t.Fatal(err)
	}
	key := timerKey("acme", "box", "builder-2", spec.TimerDeliverRetry, "m1")

	now = at.Add(Retry)
	said, err := d.Retried(t.Context(), f.timers[key])
	if r := f.timers[key]; err != nil || f.nudged["builder-2"] != 1 || r.Attempts != 1 || !r.FiresAt.Equal(now.Add(Retry)) ||
		said != "builder-2 runs with 1 held: its hook was nudged to take them (try 1)" {
		t.Fatalf("a retry with a note held: %q, %v, nudged %d, timer %+v", said, err, f.nudged["builder-2"], r)
	}

	f.inbox["builder-2"] = nil
	if said, err := d.Retried(t.Context(), f.timers[key]); err != nil || len(f.timers) != 0 || f.nudged["builder-2"] != 1 || said != "builder-2's session took what was put into it" {
		t.Errorf("a retry with the inbox empty: %q, %v, timers %v", said, err, f.timers)
	}

	f.inbox["builder-2"] = []spec.InboxNote{{ID: "m2"}}
	f.agents[0].State = spec.AgentParked
	r := spec.HostTimer{Project: "acme", Machine: "box", Agent: "builder-2", Kind: spec.TimerDeliverRetry, Ref: "m2"}
	f.timers[timerKey("acme", "box", "builder-2", spec.TimerDeliverRetry, "m2")] = r
	if said, err := d.Retried(t.Context(), r); err != nil || len(f.timers) != 0 || f.nudged["builder-2"] != 1 ||
		said != "builder-2 no longer runs here: its next start delivers what waits" {
		t.Errorf("a retry for an agent parked since: %q, %v, timers %v", said, err, f.timers)
	}
}

// A message past a note's limit is refused and said not delivered, never
// cut and reported delivered: the inbox keeps 1,000 bytes of a note, so a
// longer text put into it would reach the agent with its end gone while its
// row said delivered. One at the limit arrives whole.
//
// What it costs when this fails: a long brief is reported delivered, the
// agent works from its first thousand bytes and nobody knows the rest never
// arrived.
func TestALongMessageIsRefusedNotCutAndCalledDelivered(t *testing.T) {
	t.Parallel()
	at := epoch()
	f := newFleet(row("builder-2", "box", spec.AgentRunning, at))
	now := at.Add(time.Hour)
	d := on(f, &now)

	whole := strings.Repeat("x", spec.InboxMaxText)
	m, err := d.Deliver(t.Context(), spec.HostMessage{ID: "ok", From: "hub", To: "builder-2", Text: whole})
	if err != nil || m.Delivered.IsZero() || f.inbox["builder-2"][0].Text != whole {
		t.Fatalf("a note at the limit: %+v, %v, inbox %d notes", m, err, len(f.inbox["builder-2"]))
	}
	for _, n := range []int{1400, 4000, 16000} {
		id := fmt.Sprintf("long-%d", n)
		m, err := d.Deliver(t.Context(), spec.HostMessage{ID: id, From: "hub", To: "builder-2", Text: strings.Repeat("y", n)})
		if !errors.Is(err, spec.ErrNoteTooLong) || !m.Delivered.IsZero() {
			t.Errorf("%d bytes: delivered %v, %v; want the limit's refusal and no delivery", n, m.Delivered, err)
		}
		if _, kept := f.messages[id]; kept || len(f.inbox["builder-2"]) != 1 {
			t.Errorf("%d bytes: a row or a note was kept for a refused message: %d notes", n, len(f.inbox["builder-2"]))
		}
	}
}
