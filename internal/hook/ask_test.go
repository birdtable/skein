package hook

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A question answered for a hook is answered as the hook answers it itself:
// the same bytes on both streams and the same exit status, with the decision
// they say, whoever's environment the answering process has.
//
// What it costs when this fails: a session is refused, or let through,
// differently once the engine answers for its hook.
func TestAnAnswerIsWhatTheHookItselfSays(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, c := range map[string]struct {
		phase, event, guard, payload, contract string
		door                                   int
		want                                   spec.HookDecision
		says                                   string // the expansion's added line, for a focus
	}{
		"a command the gate lets through": {phase: "building", event: EvPreToolUse, guard: GuardGate, payload: bash("ls"), want: spec.HookAllow},
		"a push in a paused phase":        {phase: "paused", event: EvPreToolUse, guard: GuardGate, payload: bash("git push origin HEAD"), want: spec.HookRefuse},
		"a launch of another contract":    {phase: "building", event: EvPreToolUse, guard: GuardGate, payload: bash("ls"), contract: strconv.Itoa(spec.ContractVersion + 1), want: spec.HookRefuse},
		"an event that is only recorded":  {phase: "building", event: EvUserPromptSubmit, payload: `{"session_id":"s1","prompt":"hello"}`, want: spec.HookAllow},
		"a session launched before the door moved": {phase: "building", event: EvPreToolUse, guard: GuardGate, payload: bash("ls"),
			contract: strconv.Itoa(spec.ContractVersion), door: spec.DoorVersion + 1, want: spec.HookAllow},
		"a focus typed": {phase: "building", event: EvUserPromptExpansion, payload: expanded("/skein:focus 1h", "skein:focus", "1h", "plugin"),
			want: spec.HookAllow, says: "Focused on you until 03:14Z\n"},
		"an unfocus typed": {phase: "building", event: EvUserPromptExpansion, payload: expanded("/skein:unfocus", "skein:unfocus", "", "plugin"),
			want: spec.HookAllow, says: "Focus released\n"},
	} {
		own := newFixture(t, "builder-2", c.phase)
		own.d.Env.Contract = c.contract
		code := own.run(c.event, c.guard, c.payload)

		x := newFixture(t, "builder-2", c.phase)
		who := x.d.Env
		x.d.Env = Env{Project: "tidy", Agent: "hub"} // the answering process's, which the question replaces
		door := spec.DoorVersion
		if c.door != 0 {
			door = c.door
		}
		got, err := Answer(context.Background(), spec.HookAsk{
			Contract: door, Runtime: Runtime, Event: c.event, Guard: c.guard, Payload: []byte(c.payload),
			Caller: spec.HookCaller{Project: who.Project, Agent: who.Agent, StartID: who.StartID, Config: who.Config, LaunchContract: c.contract},
		}, x.d, x.d.Says)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(got.Stdout) != own.out.String() || string(got.Stderr) != own.err.String() || got.Exit != code {
			t.Errorf("%s: answered %q, %q, %d; the hook says %q, %q, %d", name, got.Stdout, got.Stderr, got.Exit, own.out.String(), own.err.String(), code)
		}
		if c.says != "" && said(t, string(got.Stdout)) != c.says {
			t.Errorf("%s: added %q to the agent's context, want %q", name, got.Stdout, c.says)
		}
		if got.Decision != c.want || got.Check() != nil {
			t.Errorf("%s: decided %q with %q (%v), want %q", name, got.Decision, got.Reason, got.Check(), c.want)
		}
		if len(x.events) != len(own.events) || (len(x.events) > 0 && x.events[len(x.events)-1].Agent != "builder-2") {
			t.Errorf("%s: recorded %v, the hook records %v, each as the asking agent", name, x.kinds(), own.kinds())
		}
	}
}

// What only the hook's own process can answer is refused as such, and
// nothing runs.
//
// What it costs when this fails: the engine waits a day for one session's
// stop, or a session starts with no env file written.
func TestAQuestionOfTheHooksOwnIsNotAnswered(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	for _, ask := range []spec.HookAsk{
		{Runtime: Runtime, Event: EvSessionStart},
		{Runtime: Runtime, Event: EvSessionStart, Guard: WakeAtBind},
		{Runtime: Runtime, Event: EvStop, Guard: WaitAtStop},
		{Runtime: Runtime, Event: EvFileChanged},
	} {
		if _, err := Answer(context.Background(), ask, x.d, x.d.Says); !errors.Is(err, ErrHooksOwn) {
			t.Errorf("%s %s: %v, want ErrHooksOwn", ask.Event, ask.Guard, err)
		}
	}
	if len(x.events) != 0 || len(x.bindings) != 0 {
		t.Errorf("it recorded %v and bound %d", x.kinds(), len(x.bindings))
	}
}

// A question the Engine's port asks alone is answered as the hook program
// answers alone: the step's lines say how long the Engine was waited for.
//
// What it costs when this fails: a call let through by a slow Engine is
// recorded as one the Engine judged (R5).
func TestAQuestionAskedAloneIsMarkedSo(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	got, err := Answer(t.Context(), spec.HookAsk{ID: "q1", Runtime: Runtime, Event: EvPreToolUse, Payload: []byte(bash("ls")),
		Caller: spec.HookCaller{Project: "acme", Agent: "builder-2"}, AloneAfter: 1500 * time.Millisecond}, x.d, nil)
	if err != nil || got.Decision != spec.HookAllow || got.Exit != 0 {
		t.Fatalf("it answered %+v, %v", got, err)
	}
	if len(x.events) == 0 {
		t.Fatal("no line was recorded")
	}
	for _, e := range x.events {
		if e.Data[keyAlone] != int64(1500) || e.Data[keyCode] != string(reasons.CauseEngineSlow) {
			t.Errorf("%s is marked %v, %v", e.Kind, e.Data[keyAlone], e.Data[keyCode])
		}
	}
}
