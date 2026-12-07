package engine_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// goneDoor takes a stop and then answers no more.
type goneDoor struct{ spec.EngineDoor }

func (goneDoor) Apply(context.Context, spec.EngineCommand) (spec.EngineQueued, error) {
	return spec.EngineQueued{}, nil
}

func (goneDoor) Applied(context.Context, string, time.Duration) (spec.EngineApplied, bool, error) {
	return spec.EngineApplied{}, true, nil
}

func (goneDoor) Up(context.Context) error { return spec.ErrEngineDown }

// An Engine closes its socket before it gives up its lock, and one started
// in between exits, so a stop is done only when the lock is free.
func TestAStopWaitsForTheEnginesLock(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	path := filepath.Join(state, spec.EngineLockName)
	held, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatalf("the lock: %v", err)
	}
	if _, err := engine.Stop(t.Context(), goneDoor{}, nil, state, 200*time.Millisecond); err == nil || !strings.Contains(err.Error(), "still holds") {
		t.Errorf("a stop with the lock held: %v, want it said as still held", err)
	}
	if err := held.Release(); err != nil {
		t.Fatalf("the lock's release: %v", err)
	}
	if _, err := engine.Stop(t.Context(), goneDoor{}, nil, state, time.Second); err != nil {
		t.Errorf("a stop with the lock free: %v", err)
	}
}
