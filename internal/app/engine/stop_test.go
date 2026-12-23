package engine_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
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

// ends is the record of a run that still ends fleets' workers, each given a
// second and a half, none of a run that ends no worker.
func ends(fleets ...string) func() (spec.EngineStop, bool, error) {
	return func() (spec.EngineStop, bool, error) {
		return spec.EngineStop{Ending: fleets, Within: 1500 * time.Millisecond}, true, nil
	}
}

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
	if _, err := engine.Stop(t.Context(), goneDoor{}, nil, state, 200*time.Millisecond, engine.Workers{Left: ends()}); err == nil || !errors.Is(err, engine.ErrStillEnding) || !strings.Contains(err.Error(), "still holds") {
		t.Errorf("a stop with the lock held: %v, want it said as still held", err)
	}
	if err := held.Release(); err != nil {
		t.Fatalf("the lock's release: %v", err)
	}
	if _, err := engine.Stop(t.Context(), goneDoor{}, nil, state, time.Second, engine.Workers{Left: ends()}); err != nil {
		t.Errorf("a stop with the lock free: %v", err)
	}
}

// A stop waits for a worker that is still ending as long as the Engine
// gives it, past its own wait, and says whose it is. Past both it fails,
// naming the fleet.
//
// What it costs when this fails: skein engine stop exits 1, and a restart
// starts nothing, though the Engine is ending as it was told.
func TestAStopWaitsOutAWorkerStillEnding(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		release bool
		fleets  []string
		want    string
	}{
		{name: "it ends in its time", release: true, fleets: []string{"acme"}},
		{name: "it does not", fleets: []string{"acme", "tidy"}, want: "still ending acme's and tidy's loops after 1.6s"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := isolate.TempDir(t)
			path := filepath.Join(state, spec.EngineLockName)
			held, err := lock.Take(path, path+".note")
			if err != nil {
				t.Fatalf("the lock: %v", err)
			}
			var said [][]string
			_, err = engine.Stop(t.Context(), goneDoor{}, nil, state, 100*time.Millisecond, engine.Workers{Left: ends(c.fleets...), Waiting: func(fleets []string, _ time.Duration) {
				said = append(said, fleets)
				if c.release { // past a second, ten times the stop's own wait
					if err := held.Release(); err != nil {
						t.Errorf("the lock's release: %v", err)
					}
				}
			}})
			if !c.release {
				defer held.Release()
			}
			if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
				t.Errorf("the stop: %v, want %q", err, c.want)
			}
			if len(said) != 1 || !slices.Equal(said[0], c.fleets) {
				t.Errorf("said waiting for %v, want %v once", said, c.fleets)
			}
		})
	}
}
