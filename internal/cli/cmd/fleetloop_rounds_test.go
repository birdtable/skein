package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// loopCtx is ctx carrying the environment the Engine hands the loop of acme,
// whose roster is file: this process's, with the fleet named.
func loopCtx(ctx context.Context, file string) context.Context {
	vars := engine.WorkerEnv(os.Environ(), spec.Fleet{Name: "acme"}, engineFleetVar) // not a child's environment
	return environ.With(ctx, filepath.Dir(file), vars)
}

// A fleet's loop applies each round's plan: in a session that applies nothing
// it is refused and runs no round, and in one that does it makes the fleet's
// round, its lines in the fleet's log and none on the process's streams, and
// says in that log when it stops.
//
// What it costs when this fails: the Engine's loop for a fleet plans
// without applying, so no agent is started or stopped.
func TestAFleetsLoopAppliesItsRounds(t *testing.T) { //nolint:paralleltest // serial: it takes the process's streams, and Lines is the package's
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	acme := spec.Fleet{Name: "acme", File: file, Kept: true}
	dryRun(t, true)
	if err := FleetLoop(loopCtx(t.Context(), file), acme); err == nil || !strings.Contains(err.Error(), "this session applies none") {
		t.Errorf("a loop in a session that applies nothing: %v, want it refused", err)
	}
	dryRun(t, false)
	p.worktree(t, "hub")
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	log := &fleetLog{}
	saidBy(t, map[string]*fleetLog{"acme": log})
	out, _ := capture(t, func() int {
		ctx, cancel := context.WithCancel(loopCtx(context.Background(), file))
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- FleetLoop(ctx, acme) }()
		// its first round planned and applied, hub's start in the ledger,
		// then a stop, as the Engine ends one
		deadline := time.After(time.Minute)
		for b := strings.Join(lines(t), "\n"); !strings.Contains(b, "started hub"); b = strings.Join(lines(t), "\n") {
			select {
			case err := <-done:
				t.Errorf("the loop ended (%v) before hub's start:\n%s", err, b)
				return 0
			case <-deadline:
				t.Errorf("no start of hub within a minute:\n%s", b)
				cancel()
				<-done
				return 0
			case <-time.After(20 * time.Millisecond):
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("a loop told to end: %v, want none", err)
		}
		return 0
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("the loop printed on the process's streams:\n%s", out)
	}
	says(t, "the fleet's log", log.String(), "plan acme: 1 to start", "the rounds stopped")
}

// rowsEngine is skein-engine's socket as a loop's rows reach it: down
// while down is set, each row it takes kept by agent.
type rowsEngine struct {
	fake.Queue // the fleet's queue and timers, read under mu
	mu         sync.Mutex
	down       bool
	rows       map[string]spec.AgentState
	orch       []spec.Orchestrator
}

func (e *rowsEngine) PutOrchestrator(_ context.Context, o spec.Orchestrator) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return fmt.Errorf("%w: engine.sock", spec.ErrEngineDown)
	}
	e.orch = append(e.orch, o)
	return nil
}

func (e *rowsEngine) PutAgentState(_ context.Context, a spec.AgentState) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return fmt.Errorf("%w: engine.sock", spec.ErrEngineDown)
	}
	e.rows[a.Agent] = a
	return nil
}

func (e *rowsEngine) SeeAgent(_ context.Context, _, _, agent string, _ time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return fmt.Errorf("%w: engine.sock", spec.ErrEngineDown)
	}
	if _, ok := e.rows[agent]; !ok {
		return spec.ErrNoAgentState
	}
	return nil
}

func (e *rowsEngine) PutQueued(ctx context.Context, q spec.Queued) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return fmt.Errorf("%w: engine.sock", spec.ErrEngineDown)
	}
	return e.Queue.PutQueued(ctx, q)
}

func (e *rowsEngine) Queued(ctx context.Context, project string) ([]spec.Queued, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return nil, fmt.Errorf("%w: engine.sock", spec.ErrEngineDown)
	}
	return e.Queue.Queued(ctx, project)
}

func (e *rowsEngine) PutTimer(ctx context.Context, t spec.Timer) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.down {
		return fmt.Errorf("%w: engine.sock", spec.ErrEngineDown)
	}
	return e.Queue.PutTimer(ctx, t)
}

// waits is whether agent's start waits in acme's queue and the round's
// timer is set.
func (e *rowsEngine) waits(agent string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	open, _ := e.Queue.Queued(context.Background(), "acme")
	_, timed := e.Timer("acme", agentrows.RoundTimer)
	return timed && slices.ContainsFunc(open, func(q spec.Queued) bool { return q.Agent == agent && q.State == spec.QueueWaiting })
}

func (e *rowsEngine) row(agent string) (spec.AgentState, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a, ok := e.rows[agent]
	return a, ok
}

// A fleet's loop sends its rows to the Engine's store each round: one
// that does not answer is said in the fleet's log and the rounds
// go on, hub started all the same; once it answers, the fleet's
// Orchestrator row reaches it, this machine since the loop began, once,
// and hub's row running, in the session its start made; builder, held
// back by the cap of 1, waits in the fleet's queue, and the round's timer
// is set; and the log says the rows are sent again.
//
// What it costs when this fails: the fleet's database holds no
// Orchestrator and no agent's state, so a reader of the record sees no one
// orchestrate the fleet and no agent run, nor any start wait; or an Engine
// that is down stops the fleet's rounds with it.
func TestAFleetsLoopSendsItsAgentsState(t *testing.T) { //nolint:paralleltest // serial: it takes the process's streams, and EngineRows and Lines are the package's
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	p.worktree(t, "hub")
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	store := &rowsEngine{down: true, rows: map[string]spec.AgentState{}}
	swap(t, &EngineRows, func(string) spec.EngineRows { return store })
	log := &fleetLog{}
	saidBy(t, map[string]*fleetLog{"acme": log})
	var hub spec.AgentState
	capture(t, func() int {
		ctx, cancel := context.WithCancel(loopCtx(context.Background(), file))
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- FleetLoop(ctx, spec.Fleet{Name: "acme", File: file, Kept: true}) }()
		ended := false
		until := func(what string, ok func() bool) bool {
			deadline := time.After(time.Minute)
			for !ok() {
				select {
				case err := <-done:
					ended = true
					t.Errorf("the loop ended (%v) before %s", err, what)
					return false
				case <-deadline:
					t.Errorf("no %s within a minute", what)
					return false
				case <-time.After(20 * time.Millisecond):
				}
			}
			return true
		}
		said := func() bool { return strings.Contains(log.String(), "the Engine was not sent") }
		if until("start of hub with the Engine down", func() bool { return strings.Contains(strings.Join(lines(t), "\n"), "started hub") }) &&
			until("the Engine down said in the log", said) {
			store.mu.Lock()
			store.down = false
			store.mu.Unlock()
			// the roster touched, a trigger, so the next round comes before the floor's
			if err := os.Chtimes(file, time.Now(), time.Now().Add(time.Second)); err != nil {
				t.Error(err)
			}
			until("hub's row running", func() bool {
				var ok bool
				hub, ok = store.row("hub")
				return ok && hub.State == spec.AgentRunning
			})
			until("builder's start waiting in the queue, and the round's timer", func() bool { return store.waits("builder") })
		}
		cancel()
		if !ended {
			if err := <-done; err != nil {
				t.Errorf("a loop told to end: %v, want none", err)
			}
		}
		return 0
	})
	if hub.Project != "acme" || hub.Session == "" || hub.Launcher == "" || hub.Machine == "" || hub.Since.IsZero() || hub.Seen.IsZero() {
		t.Errorf("hub's row is %+v, want acme's, its session, launcher and machine named", hub)
	}
	store.mu.Lock()
	orch := slices.Clone(store.orch)
	store.mu.Unlock()
	if len(orch) != 1 || orch[0].Project != "acme" || orch[0].Place != spec.PlaceMachine || orch[0].Machine != hub.Machine ||
		orch[0].Since.IsZero() || orch[0].Since.After(hub.Since) || orch[0].Protocol != spec.ContractVersion {
		t.Errorf("the Engine holds the Orchestrator rows %+v, want one: acme on this machine, since the loop's first round", orch)
	}
	says(t, "the fleet's log", log.String(), "the Engine was not sent the round's rows", "Skein Engine does not answer", "the Engine is sent the round's rows again")
}
