package agentrows

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutTimer writes the timer down, then keeps it as the store would.
func (e *engine) PutTimer(ctx context.Context, t spec.Timer) error {
	e.timers++
	if e.err != nil {
		return e.err
	}
	return e.Queue.PutTimer(ctx, t)
}

// PutQueued writes the row down, then keeps it as the store would.
func (e *engine) PutQueued(ctx context.Context, q spec.Queued) error {
	e.calls = append(e.calls, "queue "+q.Agent+" "+q.State)
	if e.err != nil {
		return e.err
	}
	return e.Queue.PutQueued(ctx, q)
}

// Queued reads the open rows, or fails with err while it is set.
func (e *engine) Queued(ctx context.Context, project string) ([]spec.Queued, error) {
	if e.err != nil {
		return nil, e.err
	}
	return e.Queue.Queued(ctx, project)
}

// opened is each of e's open rows as "agent state", in seq order.
func opened(t *testing.T, e *engine) string {
	t.Helper()
	rows, err := e.Queue.Queued(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.Agent+" "+r.State)
	}
	return strings.Join(out, ", ")
}

// planOf is a whole round of the acts, each "do agent", as the loop reads
// a plan: queued or wait holds back, start starts, refused is unread.
func planOf(acts ...string) spec.QueueRound {
	r := spec.QueueRound{Whole: true}
	for _, a := range acts {
		do, agent, _ := strings.Cut(a, " ")
		r.Sights = append(r.Sights, spec.QueueSight{Agent: agent, Held: do == "queued" || do == "wait", Started: do == "start", Unread: do == "refused"})
	}
	return r
}

// A round's plan is the fleet's queue: a start held back is its agent's
// row, waiting, sent once and not again while it stays as it was; a start
// the round made ends it done; and an agent the plan judged and holds back
// no more is withdrawn, done. The round's timer is set in the first, due at
// the next.
//
// What it costs when this fails: the fleet's queue says a start waits that
// ran or was withdrawn, or every round writes the same row again.
func TestARoundsPlanIsTheFleetsQueue(t *testing.T) {
	t.Parallel()
	e := &engine{}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	until := at.Add(time.Hour)
	queued := planOf("queued builder-2", "start hub", "leave lead")
	queued.Sights[0].Until = until
	for i, c := range []struct {
		p           spec.QueueRound
		calls, open string
	}{
		{queued, "queue builder-2 waiting", "builder-2 waiting"},
		{queued, "", "builder-2 waiting"},
		{planOf("start builder-2", "leave hub"), "queue builder-2 done", ""},
		{planOf("wait lead"), "queue lead waiting", "lead waiting"},
		{planOf("leave lead"), "queue lead done", ""},
	} {
		if failed := s.Queue(t.Context(), at, c.p, time.Minute); failed != nil {
			t.Fatalf("round %d: %v", i+1, failed)
		}
		if got := e.took(); got != c.calls {
			t.Errorf("round %d sent %q, want %q", i+1, got, c.calls)
		}
		if got := opened(t, e); got != c.open {
			t.Errorf("after round %d the queue holds %q, want %q", i+1, got, c.open)
		}
	}
	if tm, ok := e.Timer("acme", RoundTimer); !ok || tm.Every != time.Minute || !tm.FiresAt.Equal(at.Add(time.Minute)) || !tm.LastFiredAt.Equal(at) {
		t.Errorf("the round's timer is %+v (%v), want every minute, last at %s", tm, ok, at)
	}
}

// The round's timer is sent once while it fires as often as it did, however
// many rounds go by: again once the interval moves, and again after a send
// the engine did not commit.
//
// What it costs when this fails: every round of a fleet at rest writes a
// row that says nothing new, so skein-database is woken each round for
// nothing; or an interval that moved, or a send that failed, is never kept.
func TestTheRoundsTimerIsSentOnlyWhereItMoved(t *testing.T) {
	t.Parallel()
	e := &engine{}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	for i, c := range []struct {
		every time.Duration
		down  error
		sent  int
	}{
		{time.Minute, spec.ErrEngineDown, 0}, // the queue's read failed first
		{time.Minute, nil, 1},
		{time.Minute, nil, 1},
		{time.Minute, nil, 1},
		{2 * time.Minute, nil, 2},
		{2 * time.Minute, nil, 2},
	} {
		e.err = c.down
		failed := s.Queue(t.Context(), at.Add(time.Duration(i)*time.Minute), planOf("leave hub"), c.every)
		if (failed != nil) != (c.down != nil) {
			t.Fatalf("round %d: %v", i+1, failed)
		}
		if e.timers != c.sent {
			t.Errorf("after round %d the timer was sent %d times, want %d", i+1, e.timers, c.sent)
		}
	}
	if tm, ok := e.Timer("acme", RoundTimer); !ok || tm.Every != 2*time.Minute {
		t.Errorf("the round's timer is %+v (%v), want every 2 minutes", tm, ok)
	}
	refused := &timerRefused{engine: engine{}, refuse: true}
	s = &Sender{Rows: refused, Project: "acme", Machine: "box"}
	for _, want := range []int{1, 2, 2} {
		s.Queue(t.Context(), at, planOf("leave hub"), time.Minute)
		if refused.timers != want {
			t.Errorf("with the first send refused the timer was sent %d times, want %d", refused.timers, want)
		}
		refused.refuse = false
	}
}

// timerRefused is an engine that reads the queue and refuses the timer
// while refuse is set.
type timerRefused struct {
	engine
	refuse bool
}

func (e *timerRefused) PutTimer(ctx context.Context, t spec.Timer) error {
	if e.refuse {
		e.timers++
		return spec.ErrEngineDown
	}
	return e.engine.PutTimer(ctx, t)
}

// A round that could not read something withdraws nothing: an agent its
// plan refused for what it could not read, or any agent of a plan that
// says it read nothing whole, keeps its waiting row. A row the Host holds
// stays its own until the round starts the agent.
//
// What it costs when this fails: a start a person queued vanishes from the
// queue because one round could not read Claude's list, or the Host loses
// a start it holds.
func TestARoundThatCouldNotReadWithdrawsNothing(t *testing.T) {
	t.Parallel()
	e := &engine{}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for _, q := range []spec.Queued{
		{Project: "acme", Action: spec.QueueStart, Agent: "builder-2", Machine: "box", State: spec.QueueWaiting, CreatedAt: at},
		{Project: "acme", Action: spec.QueueStart, Agent: "hub", Machine: "box-2", State: spec.QueueHeld, CreatedAt: at},
	} {
		if err := e.Queue.PutQueued(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	unread := planOf("leave builder-2", "leave hub")
	unread.Whole = false
	for i, p := range []spec.QueueRound{planOf("refused builder-2", "leave hub"), unread, planOf("queued hub")} {
		if failed := s.Queue(t.Context(), at, p, 0); failed != nil {
			t.Fatalf("round %d: %v", i+1, failed)
		}
		if got := e.took(); got != "" {
			t.Errorf("round %d sent %q, want nothing", i+1, got)
		}
		if got := opened(t, e); got != "builder-2 waiting, hub held" {
			t.Errorf("after round %d the queue holds %q, want builder-2's waiting and hub's held", i+1, got)
		}
	}
	if failed := s.Queue(t.Context(), at, planOf("start hub"), 0); failed != nil {
		t.Fatal(failed)
	}
	if got := opened(t, e); got != "builder-2 waiting" {
		t.Errorf("after hub started the queue holds %q, want builder-2's alone", got)
	}
	if _, ok := e.Timer("acme", RoundTimer); ok {
		t.Error("a round with no floor set the round's timer")
	}
}

// An engine that does not answer the queue's read ends the round's queue
// at once, sending nothing, said once.
//
// What it costs when this fails: a round with the engine down sends a row
// per agent, each failing, and none from a read of the queue.
func TestTheQueueWithTheEngineDownSendsNothing(t *testing.T) {
	t.Parallel()
	e := &engine{err: spec.ErrEngineDown}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	failed := s.Queue(t.Context(), time.Now(), planOf("queued builder-2", "start hub"), time.Minute)
	if len(failed) != 1 || !errors.Is(failed[0], spec.ErrEngineDown) || e.took() != "" {
		t.Errorf("the round failed %v and sent %q, want one ErrEngineDown and nothing sent", failed, e.took())
	}
}

// A round's rows go out in order, the sights first: with the engine down
// the sights' one failure is the round's, and no queue is read or sent.
//
// What it costs when this fails: a round with the engine down says its
// failure twice, or sends the queue before the agents it names.
func TestARoundsRowsGoOutSightsFirst(t *testing.T) {
	t.Parallel()
	e := &engine{err: spec.ErrEngineDown}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	if failed := s.After(t.Context(), time.Now(), nil, planOf("queued builder-2"), time.Minute); len(failed) != 1 || !errors.Is(failed[0], spec.ErrEngineDown) {
		t.Errorf("with the engine down the round failed %v, want one ErrEngineDown", failed)
	}
	e.took()
	e.err = nil
	if failed := s.After(t.Context(), time.Now(), nil, planOf("queued builder-2"), time.Minute); failed != nil {
		t.Fatal(failed)
	}
	if got := e.took(); !strings.HasPrefix(got, "orchestrator ") || !strings.HasSuffix(got, "queue builder-2 waiting") {
		t.Errorf("the round sent %q, want the Orchestrator's row first and builder-2's queue row last", got)
	}
}
