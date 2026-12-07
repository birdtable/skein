package agentrows

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
	"github.com/birdtable/skein/internal/plan"
)

// engine is the engine's rows as its writer would commit them, each call
// written down, the next err given to every call while it is set.
type engine struct {
	fake.Queue
	rows  map[string]spec.AgentState
	orch  []spec.Orchestrator
	calls []string
	err   error
}

func (e *engine) PutOrchestrator(_ context.Context, o spec.Orchestrator) error {
	e.calls = append(e.calls, "orchestrator "+o.Machine)
	if e.err != nil {
		return e.err
	}
	e.orch = append(e.orch, o)
	return nil
}

func (e *engine) PutAgentState(_ context.Context, a spec.AgentState) error {
	e.calls = append(e.calls, "put "+a.Agent+" "+a.State)
	if e.err != nil {
		return e.err
	}
	e.rows[a.Agent] = a
	return nil
}

func (e *engine) SeeAgent(_ context.Context, _, _, agent string, at time.Time) error {
	e.calls = append(e.calls, "see "+agent)
	if e.err != nil {
		return e.err
	}
	a, ok := e.rows[agent]
	if !ok {
		return fmt.Errorf("%s: %w", agent, spec.ErrNoAgentState)
	}
	a.Seen = at
	e.rows[agent] = a
	return nil
}

func (e *engine) took() string {
	s := strings.Join(e.calls, ", ")
	e.calls = nil
	return s
}

// A start, a park and a stop each send the agent's row whole, as each
// round reads it; a round that reads it running and unchanged sends its
// sign of life; a parked or stopped one unchanged sends nothing. Since
// moves only with the state, and a row's seen time only while it runs.
func TestARoundSendsWhatMovedAndASignOfLife(t *testing.T) {
	t.Parallel()
	e := &engine{rows: map[string]spec.AgentState{}}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	t0 := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	running := Sight{Agent: "hub", State: spec.AgentRunning, Session: "s1", Launcher: "tmux"}
	round := func(m int, want string, g ...Sight) {
		t.Helper()
		if failed := s.Round(t.Context(), at(m), g); failed != nil {
			t.Fatalf("round %d: %v", m, failed)
		}
		if got := e.took(); got != want {
			t.Fatalf("round %d sent %q, want %q", m, got, want)
		}
	}

	round(0, "orchestrator box, put hub running", running)
	round(1, "see hub", running)
	if got := e.rows["hub"]; !got.Since.Equal(at(0)) || !got.Seen.Equal(at(1)) || got.Session != "s1" || got.Machine != "box" || got.Project != "acme" {
		t.Fatalf("after a sign of life the engine holds %+v", got)
	}
	parked := Sight{Agent: "hub", State: spec.AgentParked, Session: "s1", Launcher: "tmux"}
	round(2, "put hub parked", parked)
	round(3, "", parked)
	if got := e.rows["hub"]; got.State != spec.AgentParked || !got.Since.Equal(at(2)) || !got.Seen.Equal(at(1)) || got.Session != "s1" {
		t.Fatalf("after a park the engine holds %+v, want parked since 2, seen 1, its session kept", got)
	}
	round(4, "put hub running", running)
	round(5, "put hub stopped", Sight{Agent: "hub", State: spec.AgentStopped, Launcher: "tmux"})
	if got := e.rows["hub"]; got.State != spec.AgentStopped || got.Session != "" || !got.Since.Equal(at(5)) || !got.Seen.Equal(at(4)) {
		t.Fatalf("after a stop the engine holds %+v, want stopped since 5, seen 4, no session", got)
	}
	// a resume in a new session is the same state with a session moved:
	// its row goes whole, since unmoved
	round(6, "put hub running", running)
	round(7, "put hub running", Sight{Agent: "hub", State: spec.AgentRunning, Session: "s2", Launcher: "tmux"})
	if got := e.rows["hub"]; got.Session != "s2" || !got.Since.Equal(at(6)) {
		t.Fatalf("after a new session the engine holds %+v, want s2 since 6", got)
	}
}

// A running agent's signs of life are Every apart: a round sooner sends
// none, and a move of its state is sent whatever the time.
func TestSignsOfLifeAreEveryApart(t *testing.T) {
	t.Parallel()
	e := &engine{rows: map[string]spec.AgentState{}}
	s := &Sender{Rows: e, Project: "acme", Machine: "box", Every: time.Minute}
	g := Sight{Agent: "hub", State: spec.AgentRunning, Session: "s1", Launcher: "tmux"}
	t0 := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	for _, r := range []struct {
		after time.Duration
		g     Sight
		want  string
	}{
		{0, g, "orchestrator box, put hub running"},
		{30 * time.Second, g, ""},
		{time.Minute, g, "see hub"},
		{90 * time.Second, g, ""},
		{100 * time.Second, Sight{Agent: "hub", State: spec.AgentParked, Session: "s1", Launcher: "tmux"}, "put hub parked"},
	} {
		if failed := s.Round(t.Context(), t0.Add(r.after), []Sight{r.g}); failed != nil {
			t.Fatal(failed)
		}
		if got := e.took(); got != r.want {
			t.Errorf("at %v sent %q, want %q", r.after, got, r.want)
		}
	}
}

// A sign of life the engine has no row for, as after its database was made
// again, sends the row whole.
func TestASignOfLifeWithNoRowSendsTheRow(t *testing.T) {
	t.Parallel()
	e := &engine{rows: map[string]spec.AgentState{}}
	s := &Sender{Rows: e, Project: "acme", Machine: "box"}
	g := Sight{Agent: "hub", State: spec.AgentRunning, Session: "s1", Launcher: "tmux"}
	now := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	_ = s.Round(t.Context(), now, []Sight{g})
	delete(e.rows, "hub")
	e.took()
	if failed := s.Round(t.Context(), now.Add(time.Minute), []Sight{g}); failed != nil {
		t.Fatal(failed)
	}
	if got := e.took(); got != "see hub, put hub running" {
		t.Fatalf("sent %q, want the sign of life, then the row", got)
	}
	if got := e.rows["hub"]; !got.Since.Equal(now) {
		t.Errorf("the row sent again holds since %v, want %v, the state unmoved", got.Since, now)
	}
}

// An engine that does not answer ends the round's sends at the first, the
// fleet's Orchestrator row, said; a refusal is said and the round sends the
// rest. Neither is taken as sent: the next round sends them again, and the
// Orchestrator row is sent until the engine commits it, then not again.
func TestAFailedSendIsSaidAndSentAgain(t *testing.T) {
	t.Parallel()
	e := &engine{rows: map[string]spec.AgentState{}, err: fmt.Errorf("%w: /state/engine/engine.sock", spec.ErrEngineDown)}
	s := &Sender{Rows: e, Project: "acme", Machine: "box", Protocol: 2}
	gs := []Sight{{Agent: "hub", State: spec.AgentRunning, Launcher: "tmux"}, {Agent: "builder-2", State: spec.AgentParked, Launcher: "tmux"}}
	now := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	failed := s.Round(t.Context(), now, gs)
	if len(failed) != 1 || !errors.Is(failed[0], spec.ErrEngineDown) || !strings.HasPrefix(failed[0].Error(), "the fleet's Orchestrator: ") {
		t.Fatalf("with no engine: %v, want one ErrEngineDown naming the Orchestrator", failed)
	}
	if got := e.took(); got != "orchestrator box" {
		t.Fatalf("with no engine sent %q, want the first only", got)
	}
	e.err = errors.New("skein-engine refused /agent-state: not owned")
	if failed := s.Round(t.Context(), now.Add(time.Minute), gs); len(failed) != 3 {
		t.Fatalf("refused: %v, want the three said", failed)
	}
	if got := e.took(); got != "orchestrator box, put hub running, put builder-2 parked" {
		t.Fatalf("refused, sent %q, want all tried", got)
	}
	e.err = nil
	if failed := s.Round(t.Context(), now.Add(2*time.Minute), gs); failed != nil {
		t.Fatal(failed)
	}
	if got := e.took(); got != "orchestrator box, put hub running, put builder-2 parked" {
		t.Fatalf("answered again, sent %q, want every row whole", got)
	}
	want := spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box", Since: now, Protocol: 2}
	if len(e.orch) != 1 || e.orch[0] != want {
		t.Errorf("the engine holds the Orchestrator %+v, want %+v, since the worker's first round", e.orch, want)
	}
	_ = s.Round(t.Context(), now.Add(3*time.Minute), gs)
	if got := e.took(); strings.Contains(got, "orchestrator") {
		t.Errorf("the committed Orchestrator row was sent again: %q", got)
	}
	s.Machine = "box-2"
	_ = s.Round(t.Context(), now.Add(4*time.Minute), gs)
	if got := e.took(); !strings.HasPrefix(got, "orchestrator box-2") {
		t.Errorf("the Orchestrator row that moved was not sent: %q", got)
	}
}

// A round's read is a sight for each agent it read: running where its
// launcher holds it alive or adopt bound it and it runs, parked where a
// park holds it, stopped otherwise; none for one never started, unread,
// or whose bound process may still run. The launcher is the session's,
// then the agent's own, then the roster's.
func TestSightsAreWhatTheRoundRead(t *testing.T) {
	t.Parallel()
	agents := []plan.Agent{{Name: "hub"}, {Name: "builder-2", Parked: true}, {Name: "builder-3"}, {Name: "fixer", Effective: config.Effective{Launcher: "superset"}},
		{Name: "adopted"}, {Name: "fresh"}, {Name: "unread"}, {Name: "bound"}, {Name: "gone"}, {Name: "parked-run", Parked: true}}
	obs := map[string]plan.Observed{
		"hub":        {Held: true, Session: "s1", Handle: spec.Handle{Launcher: "ssh"}, State: contract.Working},
		"builder-2":  {Session: "s2", State: contract.Exited},
		"builder-3":  {Held: true, Dead: true, Session: "s3", State: contract.StoppedUnexpectedly},
		"fixer":      {State: contract.Done},
		"adopted":    {Adopted: true, Session: "s5", State: contract.Idle},
		"fresh":      {State: contract.NotStarted},
		"unread":     {Held: true, State: contract.Unknown},
		"bound":      {BoundRuns: true, State: contract.Exited},
		"parked-run": {Held: true, Session: "s9", State: contract.Idle},
	}
	got := Sights(agents, obs, "tmux")
	want := []Sight{
		{Agent: "hub", State: spec.AgentRunning, Session: "s1", Launcher: "ssh"},
		{Agent: "builder-2", State: spec.AgentParked, Session: "s2", Launcher: "tmux"},
		{Agent: "builder-3", State: spec.AgentStopped, Launcher: "tmux"},
		{Agent: "fixer", State: spec.AgentStopped, Launcher: "superset"},
		{Agent: "adopted", State: spec.AgentRunning, Session: "s5", Launcher: "tmux"},
		{Agent: "parked-run", State: spec.AgentRunning, Session: "s9", Launcher: "tmux"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("sights\n got %+v\nwant %+v", got, want)
	}
}
