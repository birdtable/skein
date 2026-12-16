package formation

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Every try [runlog] push_retries allows fits in the Engine's bound on a
// command, and check refuses a count past it.
//
// What it costs when this fails: a line on a busy log is still trying when
// the Engine gives up on the command, which then says nothing of whether
// the line landed.
func TestPushRetriesFitTheEnginesBoundOnACommand(t *testing.T) {
	t.Parallel()
	if all := time.Duration(MaxPushRetries+1) * RunLogTry; all >= spec.EngineCommandBound {
		t.Errorf("%d tries of %s is %s, not under the Engine's %s", MaxPushRetries+1, RunLogTry, all, spec.EngineCommandBound)
	}
	if (&Formation{}).PushRetries() != DefaultPushRetries {
		t.Error("an unset push_retries is not the default")
	}
	for n, ok := range map[int]bool{-1: false, 0: true, MaxPushRetries: true, MaxPushRetries + 1: false} {
		var found []string
		f := &Formation{RunLog: &RunLogTable{PushRetries: &n}}
		f.checkRunLog(func(_ int, format string, _ ...any) { found = append(found, format) })
		if (len(found) == 0) != ok {
			t.Errorf("push_retries %d: findings %v", n, found)
		}
	}
}
