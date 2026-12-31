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
)

// The round's timer: the Orchestrator's loop itself, which fires each
// watch interval. Its row says since when and how often, and not each time it
// fired: a round that moved nothing writes nothing.
const (
	RoundTimer  = "round"
	RoundAction = "round"
)

// After sends a round's rows at now: the sights, then the queue of q, the
// plan the round applied as the queue reads it, and the round's timer, which
// fires each every. An engine that does not answer the sights is sent no queue.
// After returns each send that failed.
func (s *Sender) After(ctx context.Context, now time.Time, sights []spec.AgentSight, q spec.QueueRound, every time.Duration) []error {
	failed := s.Round(ctx, now, sights)
	for _, err := range failed {
		if errors.Is(err, spec.ErrEngineDown) {
			return failed
		}
	}
	return append(failed, s.Queue(ctx, now, q, every)...)
}

// Queue sends the queue rows of q, the plan the round applied at now, and
// the round's timer, where the engine has not committed that it fires each
// every: none where every is 0.
// It reads the fleet's open rows first, and sends only what moved. An
// engine that does not answer ends its sends at once. Queue returns each
// send that failed, naming its agent, or the queue or the timer.
func (s *Sender) Queue(ctx context.Context, now time.Time, q spec.QueueRound, every time.Duration) []error {
	open, err := s.Rows.Queued(ctx, s.Project)
	if err != nil {
		return []error{fmt.Errorf("the fleet's queue: %w", err)}
	}
	rows := map[string]spec.Queued{}
	for _, r := range open {
		if _, ok := rows[r.Agent]; !ok && r.Action == spec.QueueStart {
			rows[r.Agent] = r
		}
	}
	var failed []error
	for _, v := range q.Sights {
		err := s.queueOne(ctx, now, v, rows, q.Whole)
		if err == nil {
			continue
		}
		failed = append(failed, fmt.Errorf("%s's queue row: %w", v.Agent, err))
		if errors.Is(err, spec.ErrEngineDown) {
			return failed
		}
	}
	if every > 0 && every != s.timed {
		t := spec.Timer{Project: s.Project, Name: RoundTimer, Every: every, FiresAt: now.Add(every), Action: RoundAction, LastFiredAt: now}
		if err := s.Rows.PutTimer(ctx, t); err != nil {
			return append(failed, fmt.Errorf("the round's timer: %w", err))
		}
		s.timed = every
	}
	return failed
}

// queueOne sends v's agent's row as v says, over its open row, if any.
func (s *Sender) queueOne(ctx context.Context, now time.Time, v spec.QueueSight, rows map[string]spec.Queued, withdraw bool) error {
	agent := v.Agent
	row, open := rows[agent]
	switch {
	case v.Started && open:
		row.State = spec.QueueDone
		return s.Rows.PutQueued(ctx, row)
	case v.Held:
		want := spec.Queued{Project: s.Project, Action: spec.QueueStart, Agent: agent, Machine: s.Machine,
			NotBefore: v.Until, State: spec.QueueWaiting, CreatedAt: now}
		if open && (row.State == spec.QueueHeld ||
			row.State == spec.QueueWaiting && row.Machine == want.Machine && row.NotBefore.Equal(want.NotBefore)) {
			return nil
		}
		return s.Rows.PutQueued(ctx, want)
	case open && withdraw && !v.Unread && row.State == spec.QueueWaiting:
		row.State = spec.QueueDone
		return s.Rows.PutQueued(ctx, row)
	}
	return nil
}
