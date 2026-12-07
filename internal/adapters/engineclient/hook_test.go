package engineclient

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// With no engine's record the hook's question is spec.ErrEngineDown.
//
// What it costs when this fails: a hook on a machine with no engine takes a
// missing socket for an answer, or for something to wait on.
func TestAHookAskWithNoEngineIsEngineDown(t *testing.T) {
	t.Parallel()
	c := AtSocket(filepath.Join(isolate.TempDir(t), "state"))
	if _, err := c.AskHook(t.Context(), spec.HookAsk{Contract: spec.ContractVersion}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("%v, want the engine down", err)
	}
}

// A question the engine says is not its own, a fleet it does not own among
// them, is told apart from an engine that is down.
//
// What it costs when this fails: with skein up, such a session's every tool
// call is refused.
func TestAHookAskNotTheEnginesSaysSo(t *testing.T) {
	t.Parallel()
	_, state := served(t)
	_, err := AtSocket(state).AskHook(t.Context(), spec.HookAsk{Contract: spec.ContractVersion, ID: "q1", Event: "PreToolUse", Guard: "gate",
		Caller: spec.HookCaller{Project: "tidy"}})
	if !errors.Is(err, spec.ErrEngineNotAsked) || errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("%v, want the question left to the hook", err)
	}
}
