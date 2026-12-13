package cmd

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// relistLook is the Engine's keeping of acme: its old worker's, begun at
// old, until the call numbered late, and a new worker's from then on.
type relistLook struct {
	engineLooks
	mu    sync.Mutex
	calls int
	late  int
	old   time.Time
	err   error
}

func (l *relistLook) Keeping(context.Context) ([]spec.Keeping, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.err != nil {
		return nil, l.err
	}
	since := l.old
	if l.late > 0 && l.calls >= l.late {
		since = time.Now()
	}
	return []spec.Keeping{{Fleet: "acme", State: spec.KeepingKept, Since: since}}, nil
}

func (l *relistLook) listed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.late > 0 && l.calls >= l.late
}

// An up that hands anew a fleet the Engine keeps for another command (a
// start's) returns only once the Engine keeps it with the worker it started
// for the up's environment, so the next command's Command goes to that
// worker and not to the one the Engine ends; a wait the Engine never answers
// ends at its bound, and one whose keeping can't be read ends at once, each
// with up's own words and code.
//
// What it costs when this fails: a stop typed after an up is taken by the
// worker the Engine is ending, which cuts its close: "closing it failed".
func TestAnUpThatHandsAKeptFleetAnewWaitsForItsNewWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, EngineLooks and con.DryRun()
	for name, c := range map[string]struct { //nolint:paralleltest // serial: each case swaps EngineDoor and EngineLooks
		look     *relistLook
		listed   bool
		minCalls int
	}{
		"listed late":    {&relistLook{late: 3, old: time.Now().Add(-time.Hour)}, true, 3},
		"never listed":   {&relistLook{old: time.Now().Add(-time.Hour)}, false, 2},
		"keeping unread": {&relistLook{err: errors.New("no socket")}, false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := enginedTwo(t)
			if out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
				t.Fatalf("start: exit %d\n%s", code, out)
			}
			swap(t, &EngineLooks, func(string) spec.EngineLook { return c.look })
			swap(t, &relistBound, 500*time.Millisecond)
			out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
			if code != 0 || c.look.listed() != c.listed || c.look.calls < c.minCalls {
				t.Errorf("up: exit %d, new worker listed %v after %d reads; want 0, %v, at least %d\n%s", code, c.look.listed(), c.look.calls, c.listed, c.minCalls, out)
			}
			says(t, "up", out, "starting each declared agent as room frees")
		})
	}
}
