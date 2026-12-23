package runlog_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Calls counted at once by many writers are each counted, up to most and no
// further, and are let go an hour on.
//
// What it costs when this fails: two processes that write a fleet's run log
// drop each other's calls from the count, and both go on past its share.
func TestCallsCountedAtOnceAreAllCounted(t *testing.T) {
	t.Parallel()
	const most = 20
	k, now := runlog.Kept{Dir: isolate.TempDir(t)}, time.Now()
	var took atomic.Int64
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			for range 6 {
				ok, err := k.Spend(t.Context(), now, most)
				if err != nil {
					t.Error(err)
				}
				if ok {
					took.Add(1)
				}
			}
		})
	}
	wg.Wait()
	n := 0
	for _, c := range k.Spent(now) {
		n += c.N
	}
	if n != most || took.Load() != most {
		t.Errorf("%d calls taken and %d counted, want %d of each", took.Load(), n, most)
	}
	if ok, err := k.Spend(t.Context(), now.Add(runlog.SpentOver), most); err != nil || !ok {
		t.Errorf("an hour on, a call is refused: %v, %v", ok, err)
	}
}
