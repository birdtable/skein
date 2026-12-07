package hook

import (
	"context"
	"slices"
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

// With no engine, or one that does not answer in its share of the budget,
// the hook answers as it does with none, over the whole payload.
//
// What it costs when this fails: every machine without an engine loses its
// guards, or an engine that hangs takes them with it.
func TestWithNoAnswerTheHookAnswersItself(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, c := range map[string]struct {
		event, guard, payload string
		engine                asked
	}{
		"no engine is up":          {event: EvPreToolUse, guard: GuardGate, payload: bash("git push origin HEAD"), engine: asked{err: spec.ErrEngineDown}},
		"the engine never answers": {event: EvUserPromptSubmit, payload: `{"session_id":"s1","prompt":"hello"}`, engine: asked{held: true}},
	} {
		own := newFixture(t, "builder-2", "paused")
		code := own.run(c.event, c.guard, c.payload)

		x := newFixture(t, "builder-2", "paused")
		x.d.Engine = &c.engine
		if got := x.run(c.event, c.guard, c.payload); got != code || x.out.String() != own.out.String() || x.err.String() != own.err.String() {
			t.Errorf("%s: %d, %q, %q; with no engine it is %d, %q, %q", name, got, x.out.String(), x.err.String(), code, own.out.String(), own.err.String())
		}
		if len(x.events) != len(own.events) || len(own.events) == 0 {
			t.Errorf("%s: recorded %v, with no engine %v", name, x.kinds(), own.kinds())
		}
	}
}

// A lost is an engine that answers the question, recording as it does, and
// whose answer never arrives.
type lost struct{ engine Deps }

func (l lost) AskHook(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	if _, err := Answer(ctx, ask, l.engine, nil); err != nil {
		return spec.HookAnswer{}, err
	}
	return spec.HookAnswer{}, spec.ErrEngineDown
}

// An event both the engine and the hook recorded carries one id a line, so a
// record that keeps one row an id keeps it once.
//
// What it costs when this fails: a lost answer counts a prompt or a refusal
// twice.
func TestARepeatedEventKeepsItsIDs(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, c := range map[string]struct{ event, guard, payload string }{
		"a prompt":          {event: EvUserPromptSubmit, payload: `{"session_id":"s1","prompt":"hello"}`},
		"a guard's refusal": {event: EvPreToolUse, guard: GuardGate, payload: bash("git push origin HEAD")},
	} {
		engine, x := newFixture(t, "builder-2", "paused"), newFixture(t, "builder-2", "paused")
		x.d.Engine = lost{engine.d}
		x.run(c.event, c.guard, c.payload)
		theirs, own := ids(engine.events), ids(x.events)
		if len(own) == 0 || !slices.Equal(theirs, own) || len(slices.Compact(slices.Sorted(slices.Values(own)))) != len(own) {
			t.Errorf("%s: the engine wrote %q and the hook %q; want the same ids, each once a side", name, theirs, own)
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
