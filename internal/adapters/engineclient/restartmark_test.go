package engineclient

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// With nothing at the Engine's socket and its lock free, a hook's ask finds
// it restarting while the mark of a planned restart is fresh, and only down
// with no mark, with one past its limit, of a time to come or not readable,
// and once the mark is taken out.
//
// What it costs when this fails: a restart of a second stops every agent
// that calls a tool in it, or an Engine that is stopped for good reads as one
// that is coming back.
func TestAnEngineWithAFreshRestartMarkIsRestartingNotDown(t *testing.T) {
	t.Parallel()
	ask := spec.HookAsk{Contract: spec.DoorVersion, ID: "q1", Event: "PreToolUse", Caller: spec.HookCaller{Project: "tidy"}}
	for name, c := range map[string]struct {
		mark       func(state string) error
		restarting bool
	}{
		"no mark":  {mark: func(string) error { return nil }},
		"fresh":    {mark: func(s string) error { return MarkRestart(s, time.Now()) }, restarting: true},
		"stale":    {mark: func(s string) error { return MarkRestart(s, time.Now().Add(-spec.EngineRestartMost)) }},
		"to come":  {mark: func(s string) error { return MarkRestart(s, time.Now().Add(time.Hour)) }},
		"unread":   {mark: func(s string) error { return os.WriteFile(markFile(s), []byte("{"), 0o600) }},
		"over":     {mark: func(s string) error { return errors.Join(MarkRestart(s, time.Now()), EndRestart(s, time.Now())) }},
		"took out": {mark: func(s string) error { return errors.Join(MarkRestart(s, time.Now()), ClearRestart(s), ClearRestart(s)) }},
	} {
		state := isolate.TempDir(t)
		if err := door.Record(state, filepath.Join(state, "gone.sock")); err != nil {
			t.Fatal(err)
		}
		if err := c.mark(state); err != nil {
			t.Fatal(err)
		}
		_, err := HookAt(state).AskHook(t.Context(), ask)
		if !errors.Is(err, spec.ErrEngineDown) || errors.Is(err, spec.ErrEngineRestarting) != c.restarting {
			t.Errorf("%s: %v, want restarting %v, and down either way", name, err, c.restarting)
		}
	}
}

// An Engine a restart stopped, with none up since, reads as stopped by that
// restart: while its mark is fresh, once it is over and once it is old, as a
// restart that was killed half way leaves it. A stop with no mark, one before
// the mark, and a run that ended otherwise read as they are.
//
// What it costs when this fails: a restart cut between its stop and its start
// reads as a person's stop, and nobody starts the Engine again.
func TestAStopARestartMadeIsNotAPersons(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		mark   func(state string) error
		reason string
		want   bool
	}{
		"cut half way":     {mark: func(s string) error { return MarkRestart(s, at.Add(-time.Second)) }, reason: spec.EngineStopCommand, want: true},
		"its start failed": {mark: func(s string) error { return EndRestart(s, at.Add(-time.Second)) }, reason: spec.EngineStopCommand, want: true},
		"the unit's stop":  {mark: func(s string) error { return MarkRestart(s, at.Add(-time.Second)) }, reason: spec.EngineStopSignal, want: true},
		"no mark":          {mark: func(string) error { return nil }, reason: spec.EngineStopCommand},
		"marked after":     {mark: func(s string) error { return MarkRestart(s, at.Add(time.Second)) }, reason: spec.EngineStopCommand},
		"it failed":        {mark: func(s string) error { return MarkRestart(s, at.Add(-time.Second)) }, reason: spec.EngineStopFailed},
		"it has not ended": {mark: func(s string) error { return MarkRestart(s, at.Add(-time.Second)) }},
		"stopped for good": {mark: func(s string) error { return errors.Join(MarkRestart(s, at.Add(-time.Second)), ClearRestart(s)) }, reason: spec.EngineStopCommand},
	} {
		state := isolate.TempDir(t)
		if err := errors.Join(door.RecordStop(state, spec.EngineStop{At: at, Reason: c.reason}), c.mark(state)); err != nil {
			t.Fatal(err)
		}
		if s, ran, err := TracesAt(state).LastStop(); err != nil || !ran || s.Restart != c.want {
			t.Errorf("%s: %+v %v %v, want a restart's stop %v", name, s, ran, err, c.want)
		}
	}
}
