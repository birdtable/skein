package hook

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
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

// With no engine, a tool call is refused with the line a person types and
// keeps one line of the refusal, its code engine_down; any other event
// passes, a stop keeping the turn's end and the rest nothing, and the hook
// binds nothing. An engine up
// but slow is TestAnEngineUpButSlowRefusesNoToolCall's.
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
		if c.says != "" && (!strings.Contains(said, "skein's Engine isn't running") || !strings.Contains(said, c.says) || !strings.Contains(said, `"deny"`) && code != 2) {
			t.Errorf("%s: %d, %q, want a refusal saying %q", name, code, said, c.says)
		}
		want := ""
		switch {
		case c.says != "":
			want = "engine_down"
		case c.event == EvStop:
			want = "other" // the turn's end (keepTurnEnd)
		}
		if got := refusedCodes(x); got != want || len(x.bindings) != 0 {
			t.Errorf("%s: recorded %v (codes %q) and bound %d, want only %q", name, x.kinds(), got, len(x.bindings), want)
		}
	}
}

// refusedCodes is the reason codes of the refusal lines x recorded, joined,
// "" where it recorded nothing; any other line recorded is a code "other".
func refusedCodes(x *fixture) string {
	var codes []string
	for _, e := range x.events {
		code := "other"
		if e.Kind == spec.SpoolGuardDecision && e.Str("guard") == "engine" && e.Str("decision") == "deny" && e.Str("reason") != "" {
			code = e.Str("reason_code")
		}
		codes = append(codes, code)
	}
	return strings.Join(codes, ",")
}

// doorMismatched is the client's refusal of an Engine of another door number:
// spec.ErrDoorMismatch, its text the door's sentence alone.
type doorMismatched string

func (m doorMismatched) Error() string      { return string(m) }
func (doorMismatched) Is(target error) bool { return target == spec.ErrDoorMismatch }

// An Engine of another door number, as while a new skein is installed,
// refuses a guarded tool call with the door's own sentence, which names the
// Engine and the line to type; a recorded tool call goes through, answered
// alone and marked door_mismatch, and any other event passes. The hook
// starts, restarts and binds nothing.
//
// What it costs when this fails: the agent reads that the Engine gave no
// answer, or to update the plugin, while the Engine of the release before
// is the one to restart; or every tool call is refused for the minute an
// install takes.
func TestADoorMismatchRefusesAGuardedToolCallWithItsSentence(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	line := reasons.DoorMismatch(strconv.Itoa(spec.ContractVersion+1), strconv.Itoa(spec.ContractVersion))
	for name, c := range map[string]struct {
		event, guard, payload string
		refused               bool
		codes                 string
	}{
		"a guarded tool call":  {EvPreToolUse, GuardGate, bash("ls"), true, "door_mismatch"},
		"a recorded tool call": {EvPreToolUse, "", bash("ls"), false, "other"},
		"a prompt":             {EvUserPromptSubmit, "", `{"session_id":"s1","prompt":"hello"}`, false, ""},
	} {
		x := newFixture(t, "builder-2", "building")
		e := &asked{err: doorMismatched(line)}
		x.d.Engine = e
		code := x.run(c.event, c.guard, c.payload)
		said := x.out.String() + x.err.String()
		switch {
		case c.refused && (!strings.Contains(said, line) || !strings.Contains(said, "skein engine restart") || !strings.Contains(said, `"deny"`) && code != 2):
			t.Errorf("%s: %d, %q, want it refused saying %q", name, code, said, line)
		case !c.refused && (code != 0 || said != ""):
			t.Errorf("%s: %d, %q, want it to pass in silence", name, code, said)
		}
		if got := refusedCodes(x); len(e.asks) != 1 || got != c.codes || len(x.bindings) != 0 {
			t.Errorf("%s: asked %d times, recorded %v (codes %q, want %q) and bound %d", name, len(e.asks), x.kinds(), got, c.codes, len(x.bindings))
		}
		for _, ev := range x.events {
			if ev.Kind == spec.SpoolToolBefore && ev.Str(spec.KeyReasonCode) != "door_mismatch" {
				t.Errorf("%s: its step is %v, want it marked door_mismatch", name, ev.Data)
			}
		}
	}
}

// A question the engine says is not its own is refused: the hook neither
// guards nor records it.
//
// What it costs when this fails: a rule the hook still holds lets a call
// through, or refuses it, with the engine's record saying nothing.
func TestAQuestionTheEngineDoesNotAnswerIsRefused(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	x.d.Engine = &asked{err: spec.ErrEngineNotAsked}
	x.run(EvPreToolUse, GuardGate, bash("ls"))
	if said := x.out.String() + x.err.String(); !strings.Contains(said, "skein's Engine doesn't answer this hook's questions, so this tool call is refused and nothing ran. It's from an older skein. Retrying won't help: tell your lead. A person restarts it with: skein engine restart") || !strings.Contains(said, "reason: door_mismatch · retry: no") {
		t.Errorf("%q, want the call refused", said)
	}
	if said := x.out.String() + x.err.String(); strings.Contains(said, "--apply") {
		t.Errorf("%q, want the command a person types today, without --apply", said)
	}
	if got := refusedCodes(x); got != "door_mismatch" {
		t.Errorf("the hook recorded %v (codes %q), want only the refusal's line", x.kinds(), got)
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

func ids(events []spec.SpoolEvent) (out []string) {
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
