package main

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Engine's end is over what a loop and the databases' closes have by
// themselves, and what engine stop and restart wait is over the whole end,
// the stacks and the log's last flush with it.
//
// What it costs when this fails: a restart gives up on an Engine that is
// about to end, or an end that would be clean is cut.
func TestTheStopOutwaitsTheEnginesEnd(t *testing.T) {
	t.Parallel()
	const act, closes = 5 * time.Second, 4 * time.Second // a loop's act in flight, and the databases' closes
	if least := workerGrace + act + closes; least > spec.EngineEndLimit {
		t.Errorf("a loop and the closes have %s, more than the whole end's %s", least, spec.EngineEndLimit)
	}
	if most := spec.EngineEndLimit + flushLimit + exitLimit + 2*time.Second; most > spec.EngineStopWait {
		t.Errorf("the engine is gone within %s, more than the %s a stop waits", most, spec.EngineStopWait)
	}
}
