package engineclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	noticefake "github.com/birdtable/skein/internal/adapters/notice/fake"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
	"github.com/birdtable/skein/internal/kernel/spec/launchfake"
)

// rowsKeeper owns the one fleet acme, its rows kept in memory as the
// fleet's writer would commit them.
type rowsKeeper struct {
	kepttest.Kept
	heldRows
	*noticefake.Notices
	fake.Queue           // the fleet's queue; the tests call it one at a time
	factfake.FactRows    // the fleet's facts
	mu                   sync.Mutex
	rows                 map[string]spec.AgentState
	orch                 []spec.Orchestrator
	fake.Given           // what acme was last given; the test calls it one at a time
	*launchfake.Launches // what acme's starts launched
	// ledger is the chain's lines; cut, where set, is LedgerLines' error
	// once they are sent.
	ledger []string
	cut    error
	// head is every machine's chain head; anchors are the rows put.
	head     spec.Head
	anchors  []spec.AnchorRow
	events   []spec.EngineEvent
	recorded []string // each line recorded, "<project> <line>"
	// spanned, where above 0, is how many agents Report answers, each with
	// spanSessions sessions: a span longer than one answer.
	spanned int
}

// spanSessions is the sessions of each agent of a spanned report.
const spanSessions = 200

// Ledger is the fleet's rows: the fake keeps no ledger of a fleet apart.
func (k *rowsKeeper) Ledger(ctx context.Context, fleet string, _ bool) (door.Rows, error) {
	return k.Rows(ctx, fleet)
}

// TakeIn takes in nothing: these fleets' hooks keep no events unsent.
func (*rowsKeeper) TakeIn(context.Context, string) {}

func (*rowsKeeper) ShownOf(ctx context.Context, r door.Rows, project string) ([]spec.AgentShown, error) {
	return r.AgentsShown(ctx, project)
}

// RecordLine keeps the line it was sent.
func (k *rowsKeeper) RecordLine(_ context.Context, project string, line []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.recorded = append(k.recorded, project+" "+string(line))
	return nil
}

// AnchorState is head and the newest row of machine.
func (k *rowsKeeper) AnchorState(_ context.Context, machine string) (spec.AnchorState, error) {
	out := spec.AnchorState{Head: k.head}
	for _, a := range k.anchors {
		if a.Machine == machine {
			out.Last = &a
		}
	}
	return out, nil
}

// PutAnchor keeps row, refusing one with no kind as the store does.
func (k *rowsKeeper) PutAnchor(_ context.Context, row spec.AnchorRow) error {
	if row.Kind == "" {
		return fmt.Errorf("no kind: %w", spec.ErrRefusedRow)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.anchors = append(k.anchors, row)
	return nil
}

// Anchors are machine's rows.
func (k *rowsKeeper) Anchors(_ context.Context, machine string) ([]spec.AnchorRow, error) {
	var out []spec.AnchorRow
	for _, a := range k.anchors {
		if a.Machine == machine {
			out = append(out, a)
		}
	}
	return out, nil
}

// LedgerLines sends the lines of machine's chain, or every line.
func (k *rowsKeeper) LedgerAfter(_ context.Context, machine string, _ uint64, w io.Writer) error {
	for _, l := range k.ledger {
		if machine != "" && !strings.HasPrefix(l, machine+" ") {
			continue
		}
		if _, err := io.WriteString(w, l+"\n"); err != nil {
			return err
		}
	}
	return k.cut
}

func (k *rowsKeeper) Sends() (spec.SendLog, error) { return k, nil }

func (k *rowsKeeper) Own(spec.Fleet) ([]spec.EngineFleet, error) { return nil, nil }
func (k *rowsKeeper) LetGo(string) ([]spec.EngineFleet, error)   { return nil, nil }
func (k *rowsKeeper) Owned() []spec.EngineFleet                  { return nil }

// Reach gives no fleet a worker: this engine answers only for what it owns.
func (k *rowsKeeper) Reach(name, _ string, _ map[string]string) error {
	return fmt.Errorf("this test's engine gives no fleet a worker, %s among them", name)
}

func (k *rowsKeeper) Rows(_ context.Context, fleet string) (door.Rows, error) {
	if fleet != "acme" {
		return nil, fmt.Errorf("%q is %w by this engine", fleet, door.ErrNotOwned)
	}
	return k, nil
}

// PutOrchestrator keeps o, refusing a place the record does not know as
// the store does, marked ErrRefusedRow.
func (k *rowsKeeper) PutOrchestrator(_ context.Context, o spec.Orchestrator) error {
	if o.Place != spec.PlaceMachine && o.Place != spec.PlaceServer {
		return fmt.Errorf("place %q: %w", o.Place, spec.ErrRefusedRow)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.orch = append(k.orch, o)
	return nil
}

func (k *rowsKeeper) PutAgentState(_ context.Context, a spec.AgentState) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.rows[a.Agent+"@"+a.Machine] = a
	return nil
}

// PutAgentRound keeps a round's rows, a sign of life moving a held row's Seen.
func (k *rowsKeeper) PutAgentRound(_ context.Context, a spec.AgentRound) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, row := range a.Rows {
		k.rows[row.Agent+"@"+row.Machine] = row
	}
	for _, row := range a.Seen {
		if held, ok := k.rows[row.Agent+"@"+row.Machine]; ok {
			held.Seen = row.Seen
			row = held
		}
		k.rows[row.Agent+"@"+row.Machine] = row
	}
	return nil
}

func (k *rowsKeeper) SeeAgent(_ context.Context, _, machine, agent string, at time.Time) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	a, ok := k.rows[agent+"@"+machine]
	if !ok {
		return fmt.Errorf("%s on %s: %w", agent, machine, spec.ErrNoAgentState)
	}
	a.Seen = at
	k.rows[agent+"@"+machine] = a
	return nil
}

// manyRows is how many rows of 4 KiB the kind "many" holds, a hundred to a
// page: together, more than a client reads of one answer.
const manyRows = 600

func (k *rowsKeeper) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	out, _, err := k.EventPage(ctx, project, kind, from, to, nil)
	return out, err
}

func (k *rowsKeeper) EventPage(_ context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
	if kind == "many" {
		next := 0
		if after != nil {
			n, err := strconv.Atoi(after.ID)
			if err != nil || !after.At.Equal(from) {
				return nil, false, fmt.Errorf("a cursor of no row: %+v", *after)
			}
			next = n + 1
		}
		var page []spec.SpoolEvent
		for ; next < manyRows && len(page) < 100; next++ {
			page = append(page, spec.SpoolEvent{ID: strconv.Itoa(next), TS: from, Project: project, Kind: kind,
				Data: map[string]any{"text": strings.Repeat("x", 4<<10)}})
		}
		return page, next < manyRows, nil
	}
	return []spec.SpoolEvent{{ID: "q.guard.decision.1", TS: from, Project: project, Agent: "hub", Kind: kind, Src: "hook",
		Data: map[string]any{"asked": to.UTC().Format(time.RFC3339)}}}, false, nil
}

// Usage echoes what was asked in the row it answers with: the day's start
// as the day's tokens and the week's as the week's, in seconds.
func (k *rowsKeeper) Usage(_ context.Context, q spec.UsageAsk) (spec.FleetUsage, error) {
	return spec.FleetUsage{Agents: []spec.AgentTokens{{Agent: q.Project, Day: q.Day.Unix(), Week: q.Week.Unix(), WeekUnread: q.To.Unix()}}}, nil
}

// LastHooks echoes what was asked in the row it answers with.
func (k *rowsKeeper) LastHooks(_ context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	return []spec.LastHook{{Session: q.Sessions[0], Agent: "hub", Kind: q.Kinds[0], Why: q.After[0], At: q.To, After: true}}, nil
}

// Report answers one agent whose session names a transcript, which the
// door reads for its sent messages and never sends.
func (k *rowsKeeper) Report(_ context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	if k.spanned > 0 {
		out := make([]spec.ReportAgent, 0, k.spanned)
		for i := range k.spanned {
			a := spec.ReportAgent{Agent: fmt.Sprintf("builder-%03d", i), Kinds: []spec.ReportKind{}}
			for j := range spanSessions {
				a.Sessions = append(a.Sessions, spec.ReportSession{ID: fmt.Sprintf("session-%03d-%03d", i, j), Started: q.From, Transcript: "/nowhere/s.jsonl"})
			}
			out = append(out, a)
		}
		return out, nil
	}
	return []spec.ReportAgent{{Agent: "hub", Sessions: []spec.ReportSession{{ID: "s1", Started: q.From, Transcript: "/nowhere/s1.jsonl", Woke: true}},
		Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4, Unread: 5, Notes: 6}}, nil
}

func (k *rowsKeeper) AgentStates(_ context.Context, project string) ([]spec.AgentState, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []spec.AgentState
	for _, a := range k.rows {
		if a.Project == project {
			out = append(out, a)
		}
	}
	return out, nil
}

// An agent's state goes to the engine whole and its sign of life moves its
// seen time, and both read back from it; a sign of life of an agent with
// no row is ErrNoAgentState, a read of a fleet the engine does not own is
// ErrEngineNotOwned, and a write to one is its refusal, in its words.
func TestTheClientSendsAFleetsRows(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{rows: map[string]spec.AgentState{}}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	c := AtSocket(state)
	at := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	row := spec.AgentState{Project: "acme", Agent: "hub", Machine: "box", State: spec.AgentRunning,
		Session: "s1", Launcher: "tmux", Since: at, Seen: at}
	if err := c.PutAgentState(t.Context(), row); err != nil {
		t.Fatalf("PutAgentState: %v", err)
	}
	later := at.Add(time.Minute)
	if err := c.SeeAgent(t.Context(), "acme", "box", "hub", later); err != nil {
		t.Fatalf("SeeAgent: %v", err)
	}
	want := row
	want.Seen = later
	if got := k.rows["hub@box"]; !got.Seen.Equal(want.Seen) || got.State != want.State || got.Session != want.Session || got.Launcher != want.Launcher || !got.Since.Equal(want.Since) {
		t.Errorf("the engine holds %+v, want %+v", got, want)
	}
	if err := c.SeeAgent(t.Context(), "acme", "box", "builder-2", later); !errors.Is(err, spec.ErrNoAgentState) {
		t.Errorf("SeeAgent of an agent with no row: %v, want ErrNoAgentState", err)
	}
	if got, err := c.AgentStates(t.Context(), "acme"); err != nil || len(got) != 1 || got[0].Agent != "hub" || !got[0].Seen.Equal(later) ||
		got[0].Session != "s1" || got[0].State != spec.AgentRunning {
		t.Errorf("AgentStates: %+v %v, want hub's row as put and seen", got, err)
	}
	if _, err := c.AgentStates(t.Context(), "other"); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("AgentStates of a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
	err = c.SeeAgent(t.Context(), "other", "box", "hub", later)
	if err == nil || errors.Is(err, spec.ErrNoAgentState) || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("SeeAgent in a fleet not owned: %v, want the engine's refusal, not ErrNoAgentState", err)
	}
	theOrchestratorsRowGoes(t, c, k, at)
}

// theOrchestratorsRowGoes holds that c's Orchestrator row reaches k whole,
// and that a place the record refuses is ErrRefusedRow in the engine's words.
func theOrchestratorsRowGoes(t *testing.T, c Client, k *rowsKeeper, at time.Time) {
	t.Helper()
	o := spec.Orchestrator{Project: "acme", Place: spec.PlaceMachine, Machine: "box", Since: at, Protocol: spec.DoorVersion}
	if err := c.PutOrchestrator(t.Context(), o); err != nil {
		t.Fatalf("PutOrchestrator: %v", err)
	}
	if len(k.orch) != 1 || k.orch[0].Project != o.Project || k.orch[0].Place != o.Place || k.orch[0].Machine != o.Machine || !k.orch[0].Since.Equal(o.Since) || k.orch[0].Protocol != o.Protocol {
		t.Errorf("the engine holds the Orchestrator %+v, want %+v", k.orch, o)
	}
	o.Place = "moon"
	if err := c.PutOrchestrator(t.Context(), o); !errors.Is(err, spec.ErrRefusedRow) || !strings.Contains(err.Error(), "moon") {
		t.Errorf("PutOrchestrator of a place the record refuses: %v, want ErrRefusedRow in the engine's words", err)
	}
}

// With no engine at the socket, a fleet's rows are ErrEngineDown.
func TestNoEngineTakesNoRows(t *testing.T) {
	t.Parallel()
	c := AtSocket(testkit.ShortDir(t))
	at := time.Now()
	if err := c.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "hub", Machine: "box", State: spec.AgentRunning, Since: at, Seen: at}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("PutAgentState with no engine: %v, want ErrEngineDown", err)
	}
	if err := c.SeeAgent(t.Context(), "acme", "box", "hub", at); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("SeeAgent with no engine: %v, want ErrEngineDown", err)
	}
	if _, err := c.AgentStates(t.Context(), "acme"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("AgentStates with no engine: %v, want ErrEngineDown", err)
	}
}

// The client reads a fleet's event rows of one kind over a span from the
// engine's socket; a fleet it does not own is ErrEngineNotOwned.
//
// What it costs when this fails: status and report ask for another kind or
// span, or read a fleet that is not the engine's as one with no refusals.
func TestTheClientReadsAFleetsEventsOfAKind(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), &rowsKeeper{rows: map[string]spec.AgentState{}})
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	c := AtSocket(state)
	from := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

	got, err := c.EventsOfKind(t.Context(), "acme", "guard.decision", from, from.Add(time.Hour))
	if err != nil || len(got) != 1 || got[0].Kind != "guard.decision" || got[0].Project != "acme" || !got[0].TS.Equal(from) ||
		got[0].Str("asked") != "2026-12-07T10:00:00Z" {
		t.Errorf("EventsOfKind: %+v %v, want the row the keeper holds of the kind and span asked", got, err)
	}
	many, err := c.EventsOfKind(t.Context(), "acme", "many", from, from.Add(time.Hour))
	if err != nil || len(many) != manyRows || many[manyRows-1].ID != strconv.Itoa(manyRows-1) {
		t.Errorf("EventsOfKind past one answer: %d rows %v, want all %d", len(many), err, manyRows)
	}
	if _, err := c.EventsOfKind(t.Context(), "other", "guard.decision", from, from); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("EventsOfKind of a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
}
