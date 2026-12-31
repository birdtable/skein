package agentrows

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// shownRows records each message, by the agents it names, and answers err.
type shownRows struct {
	sent [][]string
	last map[string]spec.AgentShown
	err  error
}

func (r *shownRows) ShowAgents(_ context.Context, _ string, shown []spec.AgentShown) error {
	names := make([]string, 0, len(shown))
	for _, s := range shown {
		names = append(names, s.Agent)
	}
	slices.Sort(names)
	r.sent = append(r.sent, names)
	if r.err != nil {
		return r.err
	}
	if r.last == nil {
		r.last = map[string]spec.AgentShown{}
	}
	for _, s := range shown {
		r.last[s.Agent] = s
	}
	return nil
}

func (*shownRows) AgentsShown(context.Context, string) ([]spec.AgentShown, error) { return nil, nil }

// took fails unless the messages since the last call name want.
func (r *shownRows) took(t *testing.T, what string, want ...[]string) {
	t.Helper()
	if !slices.EqualFunc(r.sent, want, slices.Equal) {
		t.Errorf("%s: the messages named %v, want %v", what, r.sent, want)
	}
	r.sent = nil
}

func stateOf(agent, state string, since time.Time) spec.AgentShown {
	return spec.AgentShown{Agent: agent, State: &spec.ShownState{State: state, Since: since}, Need: &spec.ShownNeed{}}
}

// A round sends one message, of the agents that moved alone; a quiet round
// sends none; and what the Engine did not take is sent again.
//
// What it costs when this fails: a quiet fleet writes a row an agent every
// round, or a screen shows an old state for good after one lost send.
func TestWhatIsShownIsSentOnceAsItMoves(t *testing.T) {
	t.Parallel()
	r, ctx, now := &shownRows{}, t.Context(), time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	s := &Shown{Rows: r, Project: "acme"}
	send := func(told ...spec.AgentShown) error { t.Helper(); return s.Send(ctx, now, told) }
	hub, builder := stateOf("hub", "idle", now), stateOf("builder-2", "working", now)
	if err := send(hub, builder); err != nil {
		t.Fatal(err)
	}
	r.took(t, "a first round", []string{"builder-2", "hub"})
	now = now.Add(time.Minute)
	if err := send(hub, builder); err != nil {
		t.Fatal(err)
	}
	r.took(t, "a round that moved nothing")
	hub = stateOf("hub", "working", now)
	r.err = spec.ErrEngineDown
	if err := send(hub, builder); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a send the Engine did not take gave %v", err)
	}
	r.took(t, "the Engine down", []string{"hub"})
	r.err = nil
	if err := send(hub, builder, spec.AgentShown{Agent: "e2e", Context: &spec.ShownContext{}}); err == nil || !strings.Contains(err.Error(), "e2e") {
		t.Errorf("a context unread with no why gave %v, want it named", err)
	}
	r.took(t, "the next round, with an agent that can't be kept", []string{"hub"})
}

// A turn's start shows its agent working, and takes away the need it waited
// on; a need of another kind stays, and an agent shown working is left to
// its round.
//
// What it costs when this fails: an answered question still asks for a
// person, or a stalled job's need is lost at the agent's next prompt.
func TestABegunTurnIsShownWorking(t *testing.T) {
	t.Parallel()
	r, now := &shownRows{}, time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	s := &Shown{Rows: r, Project: "acme"}
	asks, stalled := stateOf("hub", "waiting on you", now), stateOf("builder-2", "idle", now)
	asks.Need, stalled.Need = &spec.ShownNeed{Need: "question"}, &spec.ShownNeed{Need: "stalled"}
	if err := s.Send(t.Context(), now, []spec.AgentShown{asks, stalled, stateOf("e2e", "working", now)}); err != nil {
		t.Fatal(err)
	}
	r.sent = nil
	at := now.Add(time.Minute)
	begin := func() {
		t.Helper()
		if err := s.Begun(t.Context(), at, map[string]time.Time{"hub": at, "builder-2": at, "e2e": at}); err != nil {
			t.Fatal(err)
		}
	}
	begin()
	r.took(t, "three turns begun, one of an agent shown working", []string{"builder-2", "hub"})
	if h := r.last["hub"]; h.State.State != "working" || !h.State.Since.Equal(at) || h.Need == nil || h.Need.Need != "" {
		t.Errorf("hub is told as %+v, want it working since its turn and needing nothing", h)
	}
	if b := r.last["builder-2"]; b.Need != nil {
		t.Errorf("builder-2's need is told as %+v, want it left as it was", b.Need)
	}
	begin()
	r.took(t, "the same turns told again")
	if err := s.Send(t.Context(), at, []spec.AgentShown{stateOf("hub", "waiting on you", at.Add(time.Second))}); err != nil {
		t.Fatal(err)
	}
	r.sent = nil
	begin()
	r.took(t, "a turn begun before the prompt its agent now waits at")
}

// Unsaved work goes each time it is read, though it is what was last sent,
// and one the Engine did not take goes with the next send, whoever that is
// of.
//
// What it costs when this fails: a stop's reading stays on the row after a
// turn put the work back as it was, or one lost send hides unsaved work
// until the agent's next turn.
func TestUnsavedWorkGoesEachTimeItIsRead(t *testing.T) {
	t.Parallel()
	r, now, dirty, none := &shownRows{}, time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC), 2, 0
	s := &Shown{Rows: r, Project: "acme"}
	hub := spec.AgentShown{Agent: "hub", Work: &spec.ShownWork{Dirty: &dirty, Unpushed: &none, Why: "2 files are changed"}}
	for _, what := range []string{"a first reading", "the same read again"} {
		if err := s.Send(t.Context(), now, []spec.AgentShown{hub}); err != nil {
			t.Fatal(err)
		}
		r.took(t, what, []string{"hub"})
	}
	r.err = spec.ErrEngineDown
	if err := s.Send(t.Context(), now, []spec.AgentShown{hub}); err == nil {
		t.Error("a send the Engine did not take gave no error")
	}
	r.took(t, "the Engine down", []string{"hub"})
	r.err, r.last = nil, nil
	builder := []spec.AgentShown{stateOf("builder-2", "idle", now)}
	if err := s.Send(t.Context(), now, builder); err != nil {
		t.Fatal(err)
	}
	r.took(t, "another agent's round", []string{"builder-2", "hub"})
	if w := r.last["hub"].Work; w == nil || w.Dirty == nil || *w.Dirty != 2 {
		t.Errorf("hub's work is sent as %+v, want what was read", w)
	}
	if err := s.Send(t.Context(), now, builder); err != nil {
		t.Fatal(err)
	}
	r.took(t, "a round after it was taken")
}
