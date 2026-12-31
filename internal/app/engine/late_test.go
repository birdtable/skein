package engine

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// doctor counts the tool calls the Engine gave no answer to: the steps
// the hook answered alone and the calls it refused for want of an answer,
// each by its token, and says nothing when there were none. A step with no
// mark, or a refusal some other guard made, counts nothing.
//
// What it costs when this fails: an Engine that answers late all day looks
// healthy, or every guard's refusal is blamed on it.
func TestDoctorCountsTheToolCallsTheEngineAnsweredLate(t *testing.T) {
	t.Parallel()
	step := func(code string) spec.SpoolEvent {
		return spec.SpoolEvent{Kind: spec.SpoolToolBefore, Data: map[string]any{spec.KeyAnsweredAlone: int64(1500), spec.KeyReasonCode: code}}
	}
	deny := func(guard, code string) spec.SpoolEvent {
		return spec.SpoolEvent{Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": guard, "decision": "deny", spec.KeyReasonCode: code}}
	}
	steps := []spec.SpoolEvent{step("engine_slow"), step("engine_failed"), step("engine_slow"), step("door_mismatch"), {Kind: spec.SpoolToolBefore, Data: map[string]any{}}}
	decisions := []spec.SpoolEvent{deny(spec.GuardEngine, "engine_slow"), deny("gate", "")}
	want := "acme, the last hour: the Engine didn't answer every tool call: 4 tool calls went ahead without its answer, decided by what the hook reads itself (engine_slow 2, door_mismatch 1, engine_failed 1), and 1 tool call was refused for want of it (engine_slow 1)"
	if got := LateOf(steps, decisions).Line("acme"); got != want {
		t.Errorf("doctor says\n %q\nwant\n %q", got, want)
	}
	if got := LateOf(steps[4:], decisions[1:]).Line("acme"); got != "" {
		t.Errorf("with none late doctor says %q", got)
	}
}
