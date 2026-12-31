package hook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// slowEngine is an engine whose lock is held and which answers no question
// before the ask gives up, as the client then names it: spec.ErrEngineSlow.
// It counts the asks it was given.
type slowEngine struct {
	mu    sync.Mutex
	asked int
}

func (u *slowEngine) AskHook(ctx context.Context, _ spec.HookAsk) (spec.HookAnswer, error) {
	u.mu.Lock()
	u.asked++
	u.mu.Unlock()
	<-ctx.Done()
	return spec.HookAnswer{}, fmt.Errorf("%w: %w", spec.ErrEngineSlow, ctx.Err())
}

// askers is how many sessions' hooks ask at once: a fleet of 31 agents.
const askers = 31

// While the engine is up and slow, 31 agents' tool calls asked at once are
// none refused: the plain PreToolUse entry answers alone inside its limit.
// The heavy-job slot still denies, the messages' guards let a send through,
// and each step is kept as an unsent record under its question's id, marked
// with how long the engine was waited for. The times of real hook processes
// are the acceptance suite's (TestThirtyOneToolCallsAtOnceAreNoneRefusedWhileTheEngineIsSlow).
//
// What it costs when this fails: under load every agent's tool calls are
// refused as if the Engine were down, and people restart an engine that was up.
func TestAnEngineUpButSlowRefusesNoToolCall(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	engine := &slowEngine{}
	x.d.Engine = engine
	x.d.Jobs = func(command string) ([]byte, bool) {
		if !strings.HasPrefix(command, "go test") {
			return nil, false
		}
		return []byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"run it as: skein job tests -- go test"}}`), true
	}
	var mu sync.Mutex
	var kept []spec.SpoolEvent
	x.d.Record = func(_ paths.Dirs, e spec.SpoolEvent) error {
		mu.Lock()
		defer mu.Unlock()
		kept = append(kept, e)
		return nil
	}
	payload := func(i int) string {
		switch i {
		case 0:
			return bash("go test ./...")
		case 1:
			return `{"session_id":"s1","tool_name":"SendMessage","tool_use_id":"tu1","tool_input":{"to":"hub","message":"B-1 is yours"}}`
		}
		return bash(fmt.Sprintf("ls %d", i))
	}
	type said struct {
		code     int
		out, err string
	}
	got := make([]said, askers)
	var wg sync.WaitGroup
	for i := range askers {
		wg.Go(func() {
			d := x.d
			var out, errw bytes.Buffer
			d.In, d.Out, d.Err = strings.NewReader(payload(i)), &out, &errw
			code := Run(Runtime, EvPreToolUse, "", d)
			got[i] = said{code, out.String(), errw.String()}
		})
	}
	wg.Wait()

	// Run gives up at its deadline with nothing said, so the slot's deny and
	// the kept steps below are each an answer given inside the limit.
	for i, s := range got {
		switch {
		case i == 0 && (s.code != 0 || !strings.Contains(s.out, "skein job tests")):
			t.Errorf("a heavy run asked alone: %d, %q, want the slot's deny", s.code, s.out)
		case i != 0 && (s.code != 0 || s.out != "" || s.err != ""):
			t.Errorf("asker %d refused while the engine was up: %d, %q, %q", i, s.code, s.out, s.err)
		}
	}
	steps := 0
	for _, e := range kept {
		if e.Kind != spec.SpoolToolBefore {
			continue
		}
		steps++
		if ms, ok := e.Data["answered_alone_ms"].(int64); !ok || ms <= 0 || e.ID == "" {
			t.Errorf("step %s kept as %v, want an id and answered_alone_ms", e.ID, e.Data)
		}
	}
	if steps != askers || engine.asked != askers {
		t.Errorf("kept %d steps of %d asked, the engine asked %d times", steps, askers, engine.asked)
	}
}

// A guarded tool call is never answered alone: with the engine up and slow
// it is refused saying so and that nothing needs starting, with whether it
// is up unread it says neither, and with the engine down it says how to start
// it. Each keeps one line of its refusal, with its code, and nothing else.
//
// What it costs when this fails: a push past the phase goes through
// unchecked, or an agent is told to start an engine that is running.
func TestAGuardedCallRefusedForNoAnswerNamesItsCause(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	kept := margin
	t.Cleanup(func() { margin = kept })
	for name, c := range map[string]struct {
		engine          spec.EngineHook
		last            *lastStop
		says, not, code string
	}{
		"up but slow": {engine: &slowEngine{}, code: "engine_slow", not: "isn't running",
			says: "skein's Engine is running but didn't answer in 40 s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again.\nreason: engine_slow · retry: safe"},
		"up not read": {engine: &asked{held: true}, code: "engine_unread", not: "isn't running",
			says: "skein couldn't tell whether the Engine is running: its lock couldn't be read. Try again; if it keeps failing, tell your lead.\nreason: engine_unread · retry: safe"},
		"down": {engine: &asked{err: spec.ErrEngineDown}, code: "engine_down", not: "is running", says: "skein-hook: refused (engine_down). skein's Engine isn't running, so this tool call is refused and nothing ran. Retrying won't help until it's started: tell your lead. A person starts it with: skein engine start\nreason: engine_down · retry: no"},
		"down since it rested": {engine: &asked{err: spec.ErrEngineDown}, last: &lastStop{stop: spec.EngineStop{Reason: spec.EngineStopRested, After: "5m0s"}}, code: "engine_rested", not: "isn't running",
			says: "skein-hook: refused (engine_rested). skein's Engine stopped by itself, since nothing had needed it for 5m0s, so this tool call is refused and nothing ran. Retrying won't help until it's started: tell your lead. A person starts it with: skein engine start\nreason: engine_rested · retry: no"},
		"down since it fell":                {engine: &asked{err: spec.ErrEngineDown}, last: &lastStop{}, code: "engine_down", not: "by itself", says: "skein-hook: refused (engine_down). skein's Engine isn't running"},
		"down, its last stop can't be read": {engine: &asked{err: spec.ErrEngineDown}, last: &lastStop{err: errors.New("no permission")}, code: "engine_down", not: "by itself", says: "skein-hook: refused (engine_down). skein's Engine isn't running"},
		"plain and down":                    {engine: &asked{err: spec.ErrEngineDown}, code: "engine_down", not: "is running", says: "skein-hook: refused (engine_down). skein's Engine isn't running, so this tool call is refused and nothing ran. Retrying won't help until it's started: tell your lead. A person starts it with: skein engine start\nreason: engine_down · retry: no"},
		"plain and not set up": {engine: &asked{err: fmt.Errorf("%w: acme was never set up", spec.ErrFleetNotSetUp)}, code: "not_set_up", not: "is running",
			says: "skein isn't set up for this fleet on this machine. Retrying won't help: tell your lead.\nreason: not_set_up · retry: no"},
		"the call failed": {engine: &asked{err: errors.New("skein-engine refused /hook/ask: context canceled\nINTERRUPT Error: Interrupted!")}, code: "engine_failed", not: "in time",
			says: "The call to skein's Engine failed, so this tool call is refused and nothing ran. Try again; if it keeps failing, tell your lead. The error: skein-engine refused /hook/ask: context canceled INTERRUPT Error: Interrupted!\nreason: engine_failed · retry: safe"},
		"the call failed with a long error": {engine: &asked{err: errors.New(strings.Repeat("x", failedLen) + "the rest")}, code: "engine_failed", not: "the rest",
			says: "The error: " + strings.Repeat("x", failedLen) + "…\nreason: engine_failed · retry: safe"},
	} {
		x := newFixture(t, "builder-2", "building")
		x.d.Engine = c.engine
		if c.last != nil {
			x.d.Traces = c.last
		}
		guard := GuardGate
		margin = time.Duration(timeoutGuard)*time.Second - 1500*time.Millisecond // the gate's 40 s as 1.5 s
		if strings.HasPrefix(name, "plain") {
			guard = ""
			margin = kept
		}
		code := x.run(EvPreToolUse, guard, bash("git push origin HEAD"))
		said := x.out.String() + x.err.String()
		if !strings.Contains(said, strings.ReplaceAll(c.says, "\n", `\n`)) || strings.Contains(said, c.not) || !strings.Contains(said, `"deny"`) && code != 2 {
			t.Errorf("%s: %d, %q, want a refusal saying %q and not %q", name, code, said, c.says, c.not)
		}
		if got := refusedCodes(x); got != c.code {
			t.Errorf("%s: recorded %v (codes %q), want only the refusal's line, %s", name, x.kinds(), got, c.code)
		}
	}
}

// lastStop is the traces of an Engine whose last run ended as stop says.
type lastStop struct {
	spec.EngineTraces
	stop spec.EngineStop
	err  error
}

func (lastStop) Restarting(time.Time) bool { return false }

func (l lastStop) LastStop() (spec.EngineStop, bool, error) { return l.stop, l.err == nil, l.err }
