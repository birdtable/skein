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

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine worker is one fleet's rounds as the Engine runs them: without
// --apply, or with a roster by a relative path, it is refused and runs no
// round; with --apply it makes the fleet's round, its lines in its log and
// none on its streams, under the fleet's watch lock, which it lets go when
// it stops.
//
// What it costs when this fails: the Engine's worker for a fleet plans
// without applying, so no agent is started or stopped, or it keeps the
// watch lock after it ends and the next worker for the fleet is refused.
func TestTheEngineWorkerRunsItsFleetsRounds(t *testing.T) { //nolint:paralleltest // serial: the worker takes the process's streams
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, true)
	out, code := capture(t, func() int { return EngineWorker(t.Context(), envDirs(t), EngineWorkerOptions{Fleet: file}) })
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "runs with --apply") {
		t.Errorf("a worker without --apply, exit %d:\n%s", code, out)
	}
	dryRun(t, false)
	p.worktree(t, "hub")
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	out, code = capture(t, func() int {
		return EngineWorker(t.Context(), envDirs(t), EngineWorkerOptions{Fleet: filepath.Base(file)})
	})
	if code != ending.Code(ending.Usage) || !strings.Contains(out, "by its full path") {
		t.Errorf("a worker on a relative roster, exit %d:\n%s", code, out)
	}

	log := filepath.Join(isolate.TempDir(t), "state", "watch.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	out, _ = capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int, 1)
		go func() { done <- EngineWorker(ctx, envDirs(t), EngineWorkerOptions{Fleet: file, Log: log}) }()
		// its first round planned and applied, hub's start in the ledger,
		// then a stop, as the Engine sends one
		deadline := time.After(time.Minute)
		for b := strings.Join(lines(t), "\n"); !strings.Contains(b, "started hub"); b = strings.Join(lines(t), "\n") {
			select {
			case c := <-done:
				t.Errorf("the worker ended (%d) before hub's start:\n%s", c, b)
				return c
			case <-deadline:
				t.Errorf("no start of hub within a minute:\n%s", b)
				cancel()
				return <-done
			case <-time.After(20 * time.Millisecond):
			}
		}
		cancel()
		return <-done
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("the worker printed on its streams:\n%s", out)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, "plan acme: 1 to start") || !strings.Contains(got, "the watch stopped") {
		t.Errorf("the worker's log lacks its round or its stop:\n%s", got)
	}
	lockFile, err := projectFile(envDirs(t), "acme", "watch.lock")
	if err != nil {
		t.Fatal(err)
	}
	lock, _, err := plan.LockWatch(t.Context(), lockFile, time.Now())
	if err != nil {
		t.Fatalf("the worker kept acme's watch lock after it stopped: %v", err)
	}
	_ = lock.Release() // the test's own lock, taken to see it was free
}

// rowsEngine is skein-engine's socket as the worker's rows reach it: down
// while down is set, each row it takes kept by agent.
type rowsEngine struct {
	mu   sync.Mutex
	down bool
	rows map[string]spec.AgentState
	orch []spec.Orchestrator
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

func (e *rowsEngine) row(agent string) (spec.AgentState, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a, ok := e.rows[agent]
	return a, ok
}

// The Engine's worker sends its fleet's rows to the Engine each round: an
// Engine that does not answer is said in the worker's log and the rounds
// go on, hub started all the same; once it answers, the fleet's
// Orchestrator row reaches it, this machine since the worker began, once,
// and hub's row running, in the session its start made, and the log says
// the state is sent again.
//
// What it costs when this fails: the fleet's database holds no
// Orchestrator and no agent's state, so a reader of the record sees no one
// orchestrate the fleet and no agent run; or an Engine that is down stops
// the fleet's rounds with it.
func TestTheEngineWorkerSendsItsAgentsState(t *testing.T) { //nolint:paralleltest // serial: the worker takes the process's streams, and EngineRows is the package's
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
	engine := &rowsEngine{down: true, rows: map[string]spec.AgentState{}}
	swap(t, &EngineRows, func(string) spec.EngineRows { return engine })
	log := filepath.Join(isolate.TempDir(t), "state", "watch.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	var hub spec.AgentState
	capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int, 1)
		go func() { done <- EngineWorker(ctx, envDirs(t), EngineWorkerOptions{Fleet: file, Log: log}) }()
		ended := -1
		until := func(what string, ok func() bool) bool {
			deadline := time.After(time.Minute)
			for !ok() {
				select {
				case ended = <-done:
					t.Errorf("the worker ended (%d) before %s", ended, what)
					return false
				case <-deadline:
					t.Errorf("no %s within a minute", what)
					return false
				case <-time.After(20 * time.Millisecond):
				}
			}
			return true
		}
		said := func() bool { b, _ := os.ReadFile(log); return strings.Contains(string(b), "the Engine was not sent") } // a log not there yet says nothing
		if until("start of hub with the Engine down", func() bool { return strings.Contains(strings.Join(lines(t), "\n"), "started hub") }) &&
			until("the Engine down said in the log", said) {
			engine.mu.Lock()
			engine.down = false
			engine.mu.Unlock()
			// the roster touched, a trigger, so the next round comes before the floor's
			if err := os.Chtimes(file, time.Now(), time.Now().Add(time.Second)); err != nil {
				t.Error(err)
			}
			until("hub's row running", func() bool {
				var ok bool
				hub, ok = engine.row("hub")
				return ok && hub.State == spec.AgentRunning
			})
		}
		cancel()
		if ended >= 0 {
			return ended
		}
		return <-done
	})
	if hub.Project != "acme" || hub.Session == "" || hub.Launcher == "" || hub.Machine == "" || hub.Since.IsZero() || hub.Seen.IsZero() {
		t.Errorf("hub's row is %+v, want acme's, its session, launcher and machine named", hub)
	}
	engine.mu.Lock()
	orch := slices.Clone(engine.orch)
	engine.mu.Unlock()
	if len(orch) != 1 || orch[0].Project != "acme" || orch[0].Place != spec.PlaceMachine || orch[0].Machine != hub.Machine ||
		orch[0].Since.IsZero() || orch[0].Since.After(hub.Since) || orch[0].Protocol != spec.ContractVersion {
		t.Errorf("the Engine holds the Orchestrator rows %+v, want one: acme on this machine, since the worker's first round", orch)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, "the Engine was not sent the round's agent state") || !strings.Contains(got, "skein-engine does not answer") ||
		!strings.Contains(got, "the Engine is sent the agent state again") {
		t.Errorf("the worker's log does not say the Engine was down, then sent again:\n%s", got)
	}
}
