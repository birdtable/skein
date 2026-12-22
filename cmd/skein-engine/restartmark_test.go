package main

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An Engine whose program was replaced leaves the mark of a planned restart
// where its login unit starts the new one, and each other end leaves none: a
// stop told, a signal, a rest, and a replaced one that nothing starts again.
//
// What it costs when this fails: every agent that calls a tool in an
// install's swap stops work, or an Engine nothing brings back reads as one
// that is on its way.
func TestAReplacedEngineItsUnitStartsAgainLeavesTheMark(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		by, reason string
		want       bool
	}{
		{spec.EngineStartedByService, spec.EngineStopReplaced, true},
		{spec.EngineStartedByHand, spec.EngineStopReplaced, false},
		{spec.EngineStartedByService, spec.EngineStopSignal, false},
		{spec.EngineStartedByService, spec.EngineStopCommand, false},
		{spec.EngineStartedByService, "", false},
	} {
		state, told := isolate.TempDir(t), 0
		stopped := marksRestart(c.by, state, func(spec.EngineStop) error { told++; return nil })
		if err := stopped(spec.EngineStop{At: time.Now(), Reason: c.reason}); err != nil {
			t.Fatal(err)
		}
		if got := engineclient.TracesAt(state).Restarting(time.Now()); got != c.want || told != 1 {
			t.Errorf("started by %s, ended %q: marked %v and its stop kept %d times, want %v and once", c.by, c.reason, got, told, c.want)
		}
	}
}
