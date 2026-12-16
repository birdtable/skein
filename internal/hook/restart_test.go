package hook

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// swapping is an Engine whose asks answer in turn from errs, the last again
// once they run out, and with answer where an err is nil.
type swapping struct {
	errs   []error
	answer spec.HookAnswer
	asks   []time.Time
}

func (s *swapping) AskHook(_ context.Context, _ spec.HookAsk) (spec.HookAnswer, error) {
	s.asks = append(s.asks, time.Now())
	err := s.errs[min(len(s.asks), len(s.errs))-1]
	if err != nil {
		return spec.HookAnswer{}, err
	}
	return s.answer, nil
}

// quickRestarts moves the restart's wait and its pauses to a test's length.
func quickRestarts(t *testing.T, wait time.Duration) {
	t.Helper()
	w, p, a := restartWait, restartPoll, downAgain
	t.Cleanup(func() { restartWait, restartPoll, downAgain = w, p, a })
	restartWait, restartPoll, downAgain = wait, 10*time.Millisecond, 20*time.Millisecond
}

// A tool call made while the Engine's program is swapped, as every install
// swaps it, is answered by the new Engine: the old one restarting (its lock
// held, its socket closed), the moment no Engine holds the lock, and the new
// one restarting until it listens are each waited out. A call whose Engine
// is still restarting at the end of the wait is refused as restarting, safe
// to try again and naming no command for a person; one whose Engine stays
// down is asked once more and refused as down, naming the command. Any other
// event is asked once and passes.
//
// What it costs when this fails: every agent's tool call during an install
// is refused as engine_down, and the agents ask a person to start an Engine
// that is already coming back.
func TestAToolCallWaitsOutAnEnginesRestart(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv, and the test moves the wait
	quickRestarts(t, 2*time.Second)
	allow := spec.HookAnswer{Stdout: []byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow"}}`)}
	restarting, down := spec.ErrEngineRestarting, spec.ErrEngineDown
	for name, c := range map[string]struct {
		event, guard string
		errs         []error
		wait         time.Duration
		asks         int // 0: any number
		says, code   string
	}{
		"a swap, the plain entry": {event: EvPreToolUse, errs: []error{restarting, restarting, down, restarting, nil}, asks: 5, says: "permissionDecision\":\"allow"},
		"a swap, the gate":        {event: EvPreToolUse, guard: GuardGate, errs: []error{down, restarting, down, restarting, nil}, asks: 5, says: "permissionDecision\":\"allow"},
		"a restart past the wait": {event: EvPreToolUse, errs: []error{restarting}, wait: 150 * time.Millisecond,
			says: "skein's Engine is restarting and didn't answer in 0 s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again in a minute; if it keeps failing, tell your lead.\\nreason: engine_restarting · retry: safe", code: "engine_restarting"},
		"a stopped Engine":     {event: EvPreToolUse, errs: []error{down}, asks: 2, says: "skein engine start --apply\\nreason: engine_down · retry: no", code: "engine_down"},
		"a prompt, restarting": {event: EvUserPromptSubmit, errs: []error{restarting}, asks: 1},
	} {
		if c.wait != 0 {
			restartWait = c.wait
		}
		x := newFixture(t, "builder-2", "building")
		e := &swapping{errs: c.errs, answer: allow}
		x.d.Engine = e
		payload := bash("ls")
		if c.event == EvUserPromptSubmit {
			payload = `{"session_id":"s1","prompt":"hello"}`
		}
		x.run(c.event, c.guard, payload)
		said := x.out.String() + x.err.String()
		if c.says == "" && said != "" || !strings.Contains(said, c.says) {
			t.Errorf("%s: said %q, want %q", name, said, c.says)
		}
		if c.asks != 0 && len(e.asks) != c.asks {
			t.Errorf("%s: asked %d times, want %d", name, len(e.asks), c.asks)
		}
		if c.code == "engine_restarting" && strings.Contains(said, "skein engine start") {
			t.Errorf("%s: a restarting Engine's refusal names a person's command: %q", name, said)
		}
		if got := refusedCodes(x); got != c.code {
			t.Errorf("%s: recorded codes %q, want %q", name, got, c.code)
		}
		restartWait = 2 * time.Second
	}
}

// The plain tool-call entry's budget holds a restart's wait, yet its first
// ask gives up as soon as before the wait was added, so a slow Engine is
// answered alone in a second, not in twelve.
//
// What it costs when this fails: every tool call made while the Engine is
// loaded waits eleven seconds before it is answered alone.
func TestThePlainEntrysFirstAskKeepsItsSecond(t *testing.T) {
	t.Parallel()
	began := time.Now()
	end := began.Add(time.Duration(budgetOf(EvPreToolUse, ""))*time.Second - margin - aloneReserve)
	if got := budgetOf(EvPreToolUse, ""); got != timeoutTool || time.Duration(got)*time.Second < restartWait+2*time.Second {
		t.Errorf("the plain entry's budget is %d s, want %d, room for the %s wait", got, timeoutTool, restartWait)
	}
	if got := askBy(EvPreToolUse, "", began, end).Sub(began); got != plainAsk {
		t.Errorf("the plain entry's first ask gives up after %s, want %s", got, plainAsk)
	}
	if got := askBy(EvPreToolUse, GuardGate, began, end); !got.Equal(end) {
		t.Errorf("the gate's ask gives up at %s, want its end %s", got, end)
	}
}
