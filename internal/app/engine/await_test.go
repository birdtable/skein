package engine_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// silentDoor is an Engine that answers after answers, or never where it is
// 0: its Await ends then, at by or with ctx, as the client's does.
type silentDoor struct {
	spec.EngineDoor
	answers time.Duration
}

func (d silentDoor) Await(ctx context.Context, by time.Time) error {
	var up <-chan time.Time
	if d.answers > 0 {
		up = time.After(d.answers)
	}
	select {
	case <-up:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(by)):
		return spec.ErrEngineDown
	}
}

// A started Engine whose process has ended is waited for no longer, and
// that it ended is said with the line it left, or where its logs are. Where another Engine holds
// the lock ours ended for that, so the other is waited for; and an end
// nobody watches for, or none, is waited for as ever.
//
// What it costs when this fails: a person waits 30 s to be told of an Engine
// that ended at once, or two commands typed together both fail while the
// Engine one of them started comes up.
func TestAStartIsWaitedForOnlyWhileItRuns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		ended   bool // its process has ended
		unseen  bool // nobody watches for its end
		held    bool
		answers time.Duration
		took    time.Duration
		said    string // the line its run left
		says    string
		down    bool
	}{
		{name: "it ended", ended: true, says: "process 42 ended before the Engine answered, and said nothing; its logs are in", down: true},
		{name: "it ended and said why", ended: true, said: "choose a shorter one", says: "process 42 ended before the Engine answered: choose a shorter one (from engine.log)", down: true},
		{name: "it ended and another starts", ended: true, held: true, answers: 2 * time.Second, took: 2 * time.Second},
		{name: "it runs and answers", answers: 2 * time.Second, took: 2 * time.Second},
		{name: "it runs and never answers", took: spec.EngineStartWait, says: spec.ErrEngineDown.Error(), down: true},
		{name: "nobody watches its end", unseen: true, took: spec.EngineStartWait, says: spec.ErrEngineDown.Error(), down: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := isolate.TempDir(t)
			if c.held {
				path := filepath.Join(state, spec.EngineLockName)
				l, err := lock.Take(path, path+".note")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = l.Release() })
			}
			synctest.Test(t, func(t *testing.T) {
				var ended chan struct{} // made in here: a wait on one from outside holds the bubble's clock
				if !c.unseen {
					ended = make(chan struct{})
				}
				if c.ended {
					close(ended)
				}
				began := time.Now()
				err := engine.AwaitRun(t.Context(), silentDoor{answers: c.answers}, spec.EngineStarted{PID: 42, Ended: ended, Said: func() (string, string) { return c.said, spec.EngineLogFile }}, state, began.Add(spec.EngineStartWait))
				if took := time.Since(began); took != c.took {
					t.Errorf("waited %s, want %s", took, c.took)
				}
				if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
					t.Errorf("err = %v, want %q", err, c.says)
				}
				if c.down != errors.Is(err, spec.ErrEngineDown) {
					t.Errorf("err = %v, want ErrEngineDown %v", err, c.down)
				}
			})
		})
	}
}
