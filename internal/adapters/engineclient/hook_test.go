package engineclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/lock"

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
	if _, err := c.AskHook(t.Context(), spec.HookAsk{Contract: spec.DoorVersion}); !errors.Is(err, spec.ErrEngineDown) {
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
	_, err := AtSocket(state).AskHook(t.Context(), spec.HookAsk{Contract: spec.DoorVersion, ID: "q1", Event: "PreToolUse", Guard: "gate",
		Caller: spec.HookCaller{Project: "tidy"}})
	if !errors.Is(err, spec.ErrEngineNotAsked) || errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("%v, want the question left to the hook", err)
	}
}

// A hook's question that ends at its deadline is named by the engine's lock,
// not by the time it took: slow while the lock is held, down once nothing
// holds it, and neither where the dial is not a proven one.
//
// What it costs when this fails: a hook tells agents to start an engine that
// is running, or lets a call through while no engine runs.
func TestAHookAskPastItsDeadlineIsSlowOrDownByTheLock(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), spec.EngineLockName)
	c := Client{dial: Proven{Over: Dial{}, Lock: path}}
	late := fmt.Errorf("no answer: %w", context.DeadlineExceeded)
	l, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.slowOrDown(late); !errors.Is(err, spec.ErrEngineSlow) || errors.Is(err, spec.ErrEngineDown) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("lock held: %v, want slow", err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if err := c.slowOrDown(late); !errors.Is(err, spec.ErrEngineDown) || errors.Is(err, spec.ErrEngineSlow) {
		t.Errorf("lock let go: %v, want down", err)
	}
	if err := (Client{dial: Dial{}}).slowOrDown(late); errors.Is(err, spec.ErrEngineSlow) || errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("an unproven dial: %v, want neither", err)
	}
}

// A hook's question for a fleet this machine never set up, which the engine
// refuses in its own words, is spec.ErrFleetNotSetUp, told apart from a
// question the engine does not answer and from one that failed.
//
// What it costs when this fails: an agent in a fleet with no database here
// is told to try again, or to restart an engine that is fine.
func TestAHookAskForAFleetNeverSetUpSaysSo(t *testing.T) {
	t.Parallel()
	resp := &http.Response{StatusCode: http.StatusInternalServerError, Status: "500 Internal Server Error",
		Body: io.NopCloser(strings.NewReader(`{"error":"tidy was never set up on this machine. A person sets it up with: skein setup --apply"}`))}
	err := refusal(resp, http.MethodPost, spec.HookAskPath)
	if !errors.Is(err, spec.ErrFleetNotSetUp) || errors.Is(err, spec.ErrEngineNotAsked) || errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("%v, want the fleet named not set up", err)
	}
}
