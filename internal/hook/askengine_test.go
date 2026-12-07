package hook

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// asked is an engine that gives one answer, or one error, and keeps what it
// was asked; held, it answers only when its call is given up.
type asked struct {
	answer spec.HookAnswer
	err    error
	held   bool
	asks   []spec.HookAsk
}

func (a *asked) AskHook(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	a.asks = append(a.asks, ask)
	if a.held {
		<-ctx.Done()
		return spec.HookAnswer{}, ctx.Err()
	}
	return a.answer, a.err
}

// The engine's answer is the hook's: its bytes on both streams and its exit
// status, with nothing recorded or bound by the hook's own process.
//
// What it costs when this fails: a refusal the engine made reaches no
// session, or the event is recorded twice.
func TestTheEnginesAnswerIsTheHooks(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	e := &asked{answer: spec.HookAnswer{Decision: spec.HookRefuse, Reason: "no", Stdout: []byte("out"), Stderr: []byte("err"), Exit: 2}}
	x.d.Engine = e
	code := x.run(EvPreToolUse, GuardGate, bash("ls"))
	if code != 2 || x.out.String() != "out" || x.err.String() != "err" {
		t.Fatalf("the hook said %d, %q, %q; the engine's answer is 2, out, err", code, x.out.String(), x.err.String())
	}
	if len(x.events) != 0 || len(x.bindings) != 0 {
		t.Errorf("the hook recorded %v and bound %d beside the engine's answer", x.kinds(), len(x.bindings))
	}
	if len(e.asks) != 1 || string(e.asks[0].Payload) != bash("ls") || e.asks[0].Caller.Agent != "builder-2" || e.asks[0].Guard != GuardGate {
		t.Errorf("the engine was asked %+v", e.asks)
	}
}

// With no engine, or one that does not answer inside the entry's time, a
// tool call is refused with the line a person types, any other event passes,
// and the hook records and binds nothing.
//
// What it costs when this fails: a tool runs with no guard asked, a person
// can't type to their agent, or events pile up in files to be sent later.
func TestWithNoAnswerAToolCallIsRefusedAndNothingIsWritten(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, c := range map[string]struct {
		event, guard, payload, says string
		engine                      asked
	}{
		"a guarded tool call, no engine":  {event: EvPreToolUse, guard: GuardGate, payload: bash("ls"), says: "skein engine start", engine: asked{err: spec.ErrEngineDown}},
		"a recorded tool call, no engine": {event: EvPreToolUse, payload: bash("ls"), says: "skein engine start", engine: asked{err: spec.ErrEngineDown}},
		"a tool call, an answer too late": {event: EvPreToolUse, payload: bash("ls"), says: "no answer within", engine: asked{held: true}},
		"a prompt, no engine":             {event: EvUserPromptSubmit, payload: `{"session_id":"s1","prompt":"hello"}`, engine: asked{err: spec.ErrEngineDown}},
		"a stop, no engine":               {event: EvStop, payload: `{"session_id":"s1"}`, engine: asked{err: spec.ErrEngineDown}},
	} {
		x := newFixture(t, "builder-2", "building")
		x.d.Engine = &c.engine
		code := x.run(c.event, c.guard, c.payload)
		said := x.out.String() + x.err.String()
		if c.says == "" && (code != 0 || said != "") {
			t.Errorf("%s: %d, %q, want it to pass in silence", name, code, said)
		}
		if c.says != "" && (!strings.Contains(said, "skein is not up") || !strings.Contains(said, c.says) || !strings.Contains(said, `"deny"`) && code != 2) {
			t.Errorf("%s: %d, %q, want a refusal saying %q", name, code, said, c.says)
		}
		if len(x.events) != 0 || len(x.bindings) != 0 {
			t.Errorf("%s: recorded %v and bound %d", name, x.kinds(), len(x.bindings))
		}
	}
}

// A question the engine says is not its own is the hook's: it records and
// guards as it does with no engine.
//
// What it costs when this fails: with skein up, every tool call of a fleet
// the engine does not own, or at an entry it does not answer, is refused.
func TestAQuestionThatIsNotTheEnginesIsTheHooks(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "paused")
	x.d.Engine = &asked{err: spec.ErrEngineNotAsked}
	x.run(EvPreToolUse, GuardGate, bash("git push origin HEAD"))
	if said := x.out.String() + x.err.String(); strings.Contains(said, "skein is not up") || !strings.Contains(said, `"deny"`) {
		t.Errorf("%q, want the gate's own refusal", said)
	}
	if len(x.events) == 0 {
		t.Error("the hook recorded nothing")
	}
}

// The same question answered again writes its lines under the same ids, so a
// record that keeps one row an id keeps the event once.
//
// What it costs when this fails: a question put twice counts a prompt or a
// refusal twice.
func TestAQuestionAnsweredAgainKeepsItsIDs(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, ask := range map[string]spec.HookAsk{
		"a prompt":          {Event: EvUserPromptSubmit, Payload: []byte(`{"session_id":"s1","prompt":"hello"}`)},
		"a guard's refusal": {Event: EvPreToolUse, Guard: GuardGate, Payload: []byte(bash("git push origin HEAD"))},
	} {
		ask.ID, ask.Runtime = "q1", Runtime
		ask.Caller = spec.HookCaller{Project: "acme", Agent: "builder-2"}
		var written [2][]string
		for i := range written {
			x := newFixture(t, "builder-2", "paused")
			if _, err := Answer(t.Context(), ask, x.d, nil); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			written[i] = ids(x.events)
		}
		if len(written[0]) == 0 || !slices.Equal(written[0], written[1]) || len(slices.Compact(slices.Sorted(slices.Values(written[0])))) != len(written[0]) {
			t.Errorf("%s: %q then %q; want the same ids, each once", name, written[0], written[1])
		}
	}
}

func ids(events []spool.Event) (out []string) {
	for _, e := range events {
		out = append(out, e.ID)
	}
	return out
}

// A session skein did not start, and an event of the hook's own process, are
// never put to the engine; a state folder that is no full path has none.
//
// What it costs when this fails: a person's own session's words reach the
// engine, or a socket named by a file in the session's folder is believed.
func TestWhatIsNeverPutToTheEngine(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	e := &asked{}
	x.d.Engine = e
	x.run(EvSessionStart, "", `{"session_id":"s1"}`)
	x.run(EvFileChanged, "", `{"session_id":"s1","file_path":"x"}`)
	x.d.Env = Env{}
	x.run(EvPreToolUse, GuardGate, bash("ls"))
	if len(e.asks) != 0 {
		t.Errorf("the engine was asked %+v", e.asks)
	}
	was := Engine
	t.Cleanup(func() { Engine = was })
	Engine = func(paths.Dirs) spec.EngineHook { return e }
	if engineOf(paths.Dirs{State: "skein"}) != nil || engineOf(paths.Dirs{}) != nil {
		t.Error("a state folder that is no full path has an engine")
	}
}
