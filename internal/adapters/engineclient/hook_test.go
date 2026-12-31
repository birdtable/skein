package engineclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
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
// What it costs when this fails: with skein fleet start, such a session's every tool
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
		Body: io.NopCloser(strings.NewReader(`{"error":"tidy was never set up on this machine. A person sets it up with: skein fleet init"}`))}
	err := refusal(resp, http.MethodPost, spec.HookAskPath)
	if !errors.Is(err, spec.ErrFleetNotSetUp) || errors.Is(err, spec.ErrEngineNotAsked) || errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("%v, want the fleet named not set up", err)
	}
}

// A hook's question the Engine answers with "too late" is spec.ErrEngineSlow,
// said once, and one that failed in the Engine is not.
//
// What it costs when this fails: a tool call refused for want of time is told
// that its call failed, and doctor counts it so.
func TestAHookAskAnsweredTooLateIsSlow(t *testing.T) {
	t.Parallel()
	for text, slow := range map[string]bool{
		spec.ErrEngineSlow.Error() + ": the answer was ready too late": true,
		"the decision was not recorded: disk full":                     false,
	} {
		body, err := json.Marshal(spec.EngineRefusal{Contract: spec.DoorVersion, Error: text})
		if err != nil {
			t.Fatal(err)
		}
		resp := &http.Response{StatusCode: http.StatusInternalServerError, Status: "500 Internal Server Error", Body: io.NopCloser(bytes.NewReader(body))}
		err = refusal(resp, http.MethodPost, spec.HookAskPath)
		if errors.Is(err, spec.ErrEngineSlow) != slow || errors.Is(err, spec.ErrEngineDown) || strings.Count(err.Error(), text) != 1 {
			t.Errorf("%q is read as %v, want slow %t", text, err, slow)
		}
	}
}

// An install's swap, as the hook's client reads it: the old Engine holds its
// lock with its socket closed (it closes its socket first and lets go of its
// lock last), which is restarting; the moment between the two Engines, with
// no lock held, is down; the new Engine, holding the lock and serving, answers.
// Which process answers is said of the new one alone.
//
// What it costs when this fails: every tool call made during an install is
// refused as engine_down, and agents ask a person to start an Engine that is
// already coming back.
func TestAHookAskAcrossAnEnginesSwapIsRestartingThenDownThenAnswered(t *testing.T) {
	t.Parallel()
	state, sockets := testkit.ShortDir(t), testkit.ShortDir(t)
	path := filepath.Join(state, spec.EngineLockName)
	if err := door.Record(state, filepath.Join(sockets, spec.EngineSocketName)); err != nil {
		t.Fatal(err)
	}
	ask := spec.HookAsk{Contract: spec.DoorVersion, ID: "q1", Event: "PreToolUse", Caller: spec.HookCaller{Project: "tidy"}}
	old, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := HookAt(state).AskHook(t.Context(), ask); !errors.Is(err, spec.ErrEngineRestarting) || !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the old Engine's lock held, its socket closed: %v, want restarting, which is a kind of down", err)
	}
	if err := old.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := HookAt(state).AskHook(t.Context(), ask); !errors.Is(err, spec.ErrEngineDown) || errors.Is(err, spec.ErrEngineRestarting) {
		t.Errorf("no lock held: %v, want down", err)
	}
	if pid, err := HookAt(state).Answering(t.Context()); pid != 0 || !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("no lock held: process %d answers, %v; want none, down", pid, err)
	}
	next, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Release() })
	// The new Engine notes itself as the lock's holder, as skein-engine does:
	// where the socket's peer has a process number (Linux), the proof holds it
	// to the note's, and a lock with no note names process 0.
	if err := next.Note(nil); err != nil {
		t.Fatal(err)
	}
	d, err := door.Open(t.Context(), door.Dir(sockets), process.NewFleets(time.Now))
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if _, err := HookAt(state).AskHook(t.Context(), ask); errors.Is(err, spec.ErrEngineDown) || !errors.Is(err, spec.ErrEngineNotAsked) {
		t.Errorf("the new Engine serving: %v, want its answer (a fleet it does not own)", err)
	}
	if pid, err := HookAt(state).Answering(t.Context()); pid != os.Getpid() || err != nil {
		t.Errorf("the new Engine serving: process %d answers, %v; want this one, %d", pid, err, os.Getpid())
	}
}
