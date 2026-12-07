package agentrows

// The fleet's queue and its round's timer, sent after a round that applied
// its plan: each start the plan holds back is the agent's open queue row,
// waiting; each start the round made ends the agent's open row done; and
// an agent the plan judged and holds back no more has its waiting row ended
// done, withdrawn. A row the Host holds is the Host's to end, unless the
// round started the agent. A round whose plan could not read something
// withdraws nothing, and an agent the plan refused for what it could not
// read is not judged (R5: unread is never none).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// The round's timer: the Orchestrator's loop itself, which fires each
// watch interval.
const (
	RoundTimer  = "round"
	RoundAction = "round"
)

// A verdict is what one round's plan said of one agent across its
// actions: held back (queued, or waiting on the tree) until a time, if
// any, started, or neither, and whether it was judged at all.
type verdict struct {
	held, started, judged, unread bool
	until                         time.Time
}

// After sends a round's rows at now: the sights, then the queue of p, the
// plan the round applied, and the round's timer, due after every. An
// engine that does not answer the sights is sent no queue. After returns
// each send that failed.
func (s *Sender) After(ctx context.Context, now time.Time, sights []Sight, p plan.Plan, every time.Duration) []error {
	failed := s.Round(ctx, now, sights)
	for _, err := range failed {
		if errors.Is(err, spec.ErrEngineDown) {
			return failed
		}
	}
	return append(failed, s.Queue(ctx, now, p, every)...)
}

// Queue sends the queue rows of p, the plan the round applied at now, and
// the round's timer, which fires again after every: none where every is 0.
// It reads the fleet's open rows first, and sends only what moved. An
// engine that does not answer ends its sends at once. Queue returns each
// send that failed, naming its agent, or the queue or the timer.
func (s *Sender) Queue(ctx context.Context, now time.Time, p plan.Plan, every time.Duration) []error {
	open, err := s.Rows.Queued(ctx, s.Project)
	if err != nil {
		return []error{fmt.Errorf("the fleet's queue: %w", err)}
	}
	rows := map[string]spec.Queued{}
	for _, q := range open {
		if _, ok := rows[q.Agent]; !ok && q.Action == spec.QueueStart {
			rows[q.Agent] = q
		}
	}
	withdraw := p.Unread == "" && p.NoList == ""
	var failed []error
	for _, agent := range agentsOf(p) {
		err := s.queueOne(ctx, now, agent, verdictOf(p, agent), rows, withdraw)
		if err == nil {
			continue
		}
		failed = append(failed, fmt.Errorf("%s's queue row: %w", agent, err))
		if errors.Is(err, spec.ErrEngineDown) {
			return failed
		}
	}
	if every > 0 {
		t := spec.Timer{Project: s.Project, Name: RoundTimer, Every: every, FiresAt: now.Add(every), Action: RoundAction, LastFiredAt: now}
		if err := s.Rows.PutTimer(ctx, t); err != nil {
			failed = append(failed, fmt.Errorf("the round's timer: %w", err))
		}
	}
	return failed
}

// queueOne sends agent's row as v says, over its open row, row, if any.
func (s *Sender) queueOne(ctx context.Context, now time.Time, agent string, v verdict, rows map[string]spec.Queued, withdraw bool) error {
	row, open := rows[agent]
	switch {
	case v.started && open:
		row.State = spec.QueueDone
		return s.Rows.PutQueued(ctx, row)
	case v.held:
		want := spec.Queued{Project: s.Project, Action: spec.QueueStart, Agent: agent, Machine: s.Machine,
			NotBefore: v.until, State: spec.QueueWaiting, CreatedAt: now}
		if open && (row.State == spec.QueueHeld ||
			row.State == spec.QueueWaiting && row.Machine == want.Machine && row.NotBefore.Equal(want.NotBefore)) {
			return nil
		}
		return s.Rows.PutQueued(ctx, want)
	case open && withdraw && v.judged && !v.unread && row.State == spec.QueueWaiting:
		row.State = spec.QueueDone
		return s.Rows.PutQueued(ctx, row)
	}
	return nil
}

// agentsOf are the agents p's actions name, each once, in their order.
func agentsOf(p plan.Plan) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range p.Actions {
		if a.Agent != "" && !seen[a.Agent] {
			seen[a.Agent] = true
			out = append(out, a.Agent)
		}
	}
	return out
}

// verdictOf is what p's actions say of agent.
func verdictOf(p plan.Plan, agent string) verdict {
	var v verdict
	for _, a := range p.Actions {
		if a.Agent != agent {
			continue
		}
		v.judged = true
		switch a.Do {
		case plan.Queued, plan.Wait:
			v.held = true
			if a.Until != nil {
				v.until = a.Until.UTC()
			}
		case plan.Start, plan.Resume, plan.Restart:
			v.started = true
		case plan.Refused:
			v.unread = true
		}
	}
	return v
}
