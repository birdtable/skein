// Package deliver is the Host role's delivery of a message into an agent's
// session on its own machine (HOST-8), whether or not the Orchestrator is
// up. A message for an agent this machine runs goes into its inbox, which
// its session's hook hands over, and is a messages row: delivered where
// the session runs, held until its next start where it is parked or
// stopped. A running session's hook that has not taken it is nudged again
// by a deliver_retry timer, until its inbox is empty or it no longer runs.
// A message for an agent another machine hosts is held in the outbox until
// the link is back. Nothing here goes between machines: that is ORCH-5's.
package deliver

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Retry is how long a running session's hook has to take what was put into
// its inbox before it is nudged again: one round of up --watch, which nudges
// an idle agent's held notes today.
const Retry = 30 * time.Second

// A Deliverer delivers the messages of one fleet, Project, on one machine,
// Machine, whose skein state folder is State.
type Deliverer struct {
	Project string
	Machine string
	State   string
	// Inbox is where a note waits for an agent; a nudger as well, for the
	// retry.
	Inbox spec.Inbox
	// Held keeps each note put into the inbox in the fleet's database as
	// well, until the agent's session takes it; nil keeps it in Inbox alone.
	Held spec.InboxRows
	// Agents are the fleet's agent_state rows, by agent.
	Agents func(ctx context.Context) ([]spec.AgentState, error)
	// Messages and Timers are the fleet's rows, through its one writer.
	Messages spec.HostMessages
	Timers   spec.HostTimers
	// Outbox holds a message for another machine's agent; nil is no
	// outbox, and such a message is refused with spec.ErrNoOutbox.
	Outbox spec.Outbox
	// Now is the time, read once per call.
	Now func() time.Time
}

// Deliver takes m, a message for m.To, and says what became of it: its
// messages row, Delivered where it went into a running session here, Held
// with why where it waits. m.Project and m.Machine are set to the
// Deliverer's. A message it could not take is an error, and its row says
// how far it got where it got anywhere.
func (d Deliverer) Deliver(ctx context.Context, m spec.HostMessage) (spec.HostMessage, error) {
	now := d.Now()
	m.Project, m.Machine, m.Delivered, m.Held, m.Session = d.Project, d.Machine, time.Time{}, "", ""
	if m.At.IsZero() {
		m.At = now
	}
	row, found, err := d.hosting(ctx, m.To)
	if err != nil {
		return m, fmt.Errorf("where %s runs, so its message: %w", m.To, err)
	}
	if found && row.Machine != d.Machine {
		m.Held = fmt.Sprintf("%s runs on %s: held in the outbox until the link is back", m.To, row.Machine)
		if d.Outbox == nil {
			return m, fmt.Errorf("%s runs on %s: %w", m.To, row.Machine, spec.ErrNoOutbox)
		}
		if err := d.Outbox.HoldMessage(ctx, m, row.Machine); err != nil {
			return m, fmt.Errorf("hold %s's message for %s: %w", m.To, row.Machine, err)
		}
		return m, nil
	}
	note := spec.InboxNote{ID: m.ID, At: m.At, From: m.From, Text: m.Text, Ticket: m.Ticket}
	if err := d.Inbox.Post(d.State, d.Project, m.To, note); err != nil {
		return m, fmt.Errorf("put the message into %s's inbox: %w", m.To, err)
	}
	if d.Held != nil {
		if err := d.Held.HoldNote(ctx, spec.HeldNote{Project: d.Project, Machine: d.Machine, Agent: m.To, InboxNote: note}); err != nil {
			return m, fmt.Errorf("the message is in %s's inbox, and is not held in the fleet's: %w", m.To, err)
		}
	}
	switch {
	case !found:
		m.Held = m.To + " has not run on this machine: its first start delivers it"
	case row.State != spec.AgentRunning:
		m.Held = fmt.Sprintf("%s is %s: its next start delivers it", m.To, row.State)
	default:
		m.Delivered, m.Session = now, row.Session
	}
	if err := d.Messages.PutMessage(ctx, m); err != nil {
		return m, fmt.Errorf("the message is in %s's inbox, and its row is not written: %w", m.To, err)
	}
	if m.Delivered.IsZero() {
		return m, nil
	}
	t := spec.HostTimer{Project: d.Project, Machine: d.Machine, Agent: m.To, Kind: spec.TimerDeliverRetry, Ref: m.ID,
		FiresAt: now.Add(Retry), SetAt: now}
	if err := d.Timers.PutHostTimer(ctx, t); err != nil {
		return m, fmt.Errorf("the message is delivered, and its retry is not set: %w", err)
	}
	return m, nil
}

// Retried is what a deliver_retry timer does when it fires: where its
// agent still runs here with notes in its inbox, its hook is nudged and the
// timer set again; where the inbox is empty, or the agent no longer runs
// here, the timer is dropped, since its next start delivers what waits. It
// says what it did, as a line.
func (d Deliverer) Retried(ctx context.Context, t spec.HostTimer) (string, error) {
	drop := func(why string) (string, error) {
		if err := d.Timers.DropHostTimer(ctx, t.Project, t.Machine, t.Agent, t.Kind, t.Ref); err != nil {
			return "", fmt.Errorf("drop %s's delivery retry: %w", t.Agent, err)
		}
		return why, nil
	}
	row, found, err := d.hosting(ctx, t.Agent)
	if err != nil {
		return "", fmt.Errorf("where %s runs, so its delivery retry: %w", t.Agent, err)
	}
	if !found || row.Machine != d.Machine || row.State != spec.AgentRunning {
		return drop(t.Agent + " no longer runs here: its next start delivers what waits")
	}
	n, err := d.Inbox.Pending(d.State, d.Project, t.Agent)
	if err != nil {
		return "", fmt.Errorf("what waits in %s's inbox: %w", t.Agent, err)
	}
	if n == 0 {
		return drop(t.Agent + "'s session took what was put into it")
	}
	nudger, ok := d.Inbox.(spec.InboxNudger)
	if !ok {
		return "", errors.New("this inbox can't nudge a session's hook")
	}
	if err := nudger.Nudge(d.State, d.Project, t.Agent); err != nil {
		return "", fmt.Errorf("nudge %s's hook: %w", t.Agent, err)
	}
	now := d.Now()
	t.Attempts++
	t.FiresAt, t.SetAt = now.Add(Retry), now
	if err := d.Timers.PutHostTimer(ctx, t); err != nil {
		return "", fmt.Errorf("%s's hook is nudged, and its next retry is not set: %w", t.Agent, err)
	}
	return fmt.Sprintf("%s runs with %d held: its hook was nudged to take them (try %d)", t.Agent, n, t.Attempts), nil
}

// hosting is agent's agent_state row, the one seen last where it has rows
// on two machines, and whether it has one.
func (d Deliverer) hosting(ctx context.Context, agent string) (spec.AgentState, bool, error) {
	rows, err := d.Agents(ctx)
	if err != nil {
		return spec.AgentState{}, false, err
	}
	var out spec.AgentState
	found := false
	for _, r := range rows {
		if r.Agent == agent && (!found || r.Seen.After(out.Seen)) {
			out, found = r, true
		}
	}
	return out, found, nil
}
