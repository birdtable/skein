package hook

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// lateAllow is an answer the Engine gives after the hook stopped waiting.
const lateAllow = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","permissionDecisionReason":"late"}}`

// late is an Engine that would answer allow, but only after the window: the
// ask gives up first, naming cause, or the deadline alone where cause is nil.
type late struct{ cause error }

func (l late) AskHook(ctx context.Context, _ spec.HookAsk) (spec.HookAnswer, error) {
	select {
	case <-time.After(time.Minute):
		return spec.HookAnswer{Stdout: []byte(lateAllow)}, nil
	case <-ctx.Done():
		if l.cause != nil {
			return spec.HookAnswer{}, fmt.Errorf("%w: %w", l.cause, ctx.Err())
		}
		return spec.HookAnswer{}, ctx.Err()
	}
}

// A slow Engine is not a down one. With the Engine answering past the
// window, or not answering this hook's question, every kind of tool call
// goes through the plain entry, each of its lines marked answered alone with
// why, and none says the late answer's allow (R5); the entries that refuse
// are exactly needsTheEngine's list, the closed guards.
//
// What it costs when this fails: a loaded Engine, or one a release behind
// during an install, refuses every agent's tool calls as if it were down, or
// a push goes past the gate unchecked.
func TestASlowEngineRefusesOnlyTheEntriesThatNeedIt(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	kept := margin
	t.Cleanup(func() { margin = kept })
	plain := map[string]string{
		"Bash":        bash("ls"),
		"Edit":        `{"session_id":"s1","cwd":"/data/skein/acme/agents/builder-2","hook_event_name":"PreToolUse","tool_name":"Edit","tool_use_id":"toolu_1","tool_input":{"file_path":"/data/skein/acme/agents/builder-2/a.go","old_string":"a","new_string":"b"}}`,
		"SendMessage": `{"session_id":"s1","cwd":"/data/skein/acme/agents/builder-2","hook_event_name":"PreToolUse","tool_name":"SendMessage","tool_use_id":"toolu_1","tool_input":{"to":"hub","message":"B-1 is yours"}}`,
	}
	closed := map[string]string{
		GuardGate: bash("git push origin HEAD"),
		GuardAsk:  `{"session_id":"s1","cwd":"/data/skein/acme/agents/builder-2","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_use_id":"toolu_1","tool_input":{"questions":[]}}`,
	}
	if got, want := slices.Sorted(maps.Keys(closed)), slices.Sorted(maps.Keys(Closed)); !slices.Equal(got, want) {
		t.Fatalf("the test asks %v, and the closed guards are %v", got, want)
	}
	for name, c := range map[string]struct {
		engine spec.EngineHook
		code   string
	}{
		"up but slow":      {late{spec.ErrEngineSlow}, "engine_slow"},
		"lock unread":      {late{}, "engine_unread"},
		"another door":     {&asked{err: fmt.Errorf("%w: the Engine speaks 16 and this skein 19", spec.ErrDoorMismatch)}, "door_mismatch"},
		"an older Engine":  {&asked{err: spec.ErrEngineNotAsked}, "door_mismatch"},
		"the call failing": {&asked{err: errors.New("connection reset by peer")}, "engine_failed"},
	} {
		var refusing []string
		for entry, payload := range closed {
			x := newFixture(t, "builder-2", "building")
			x.d.Engine = c.engine
			margin = time.Duration(budgetOf(EvPreToolUse, entry))*time.Second - 800*time.Millisecond
			code := x.run(EvPreToolUse, entry, payload)
			said := x.out.String() + x.err.String()
			if code == 0 && !strings.Contains(said, `"deny"`) {
				t.Errorf("%s: the %s entry let the call through: %q", name, entry, said)
				continue
			}
			refusing = append(refusing, entry)
			if got := refusedCodes(x); got != c.code {
				t.Errorf("%s: the %s entry recorded codes %q, want %s", name, entry, got, c.code)
			}
		}
		for tool, payload := range plain {
			x := newFixture(t, "builder-2", "building")
			x.d.Engine = c.engine
			margin = 1100 * time.Millisecond // the plain entry's 2 s as 0.9 s
			code := x.run(EvPreToolUse, "", payload)
			said := x.out.String() + x.err.String()
			if code != 0 || strings.Contains(said, "deny") || strings.Contains(said, "late") {
				t.Errorf("%s: a %s call: %d, %q, want it through with nothing said", name, tool, code, said)
			}
			steps := 0
			for _, e := range x.events {
				if e.Kind == spec.SpoolToolBefore {
					steps++
				}
				if _, ok := e.Data[spec.KeyAnsweredAlone]; !ok || e.Str(spec.KeyReasonCode) != c.code {
					t.Errorf("%s: a %s call's %s line is %v, want it marked answered alone, %s", name, tool, e.Kind, e.Data, c.code)
				}
				if e.Str("guard") == spec.GuardEngine || e.Str("decision") == spec.GuardAllow && e.Str("guard") == "" {
					t.Errorf("%s: a %s call recorded %v, a decision no guard made", name, tool, e.Data)
				}
			}
			if steps != 1 {
				t.Errorf("%s: a %s call kept %d steps (%v), want 1", name, tool, steps, x.kinds())
			}
		}
		if want := slices.Sorted(maps.Keys(Closed)); !slices.Equal(slices.Sorted(slices.Values(refusing)), want) {
			t.Errorf("%s: the entries refusing are %v, want needsTheEngine's %v", name, refusing, want)
		}
	}
}
