package plan

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Stops at once each keep their hold: every one reads the holds the others
// wrote, under the file's own lock, and none writes over another's agent,
// a park's and a release's among them.
//
// What it costs when this fails: two people stop two agents at once, one
// hold is lost, and a round starts again an agent a person just stopped.
func TestStopsAtOnceKeepEveryHold(t *testing.T) {
	t.Parallel()
	path := filepath.Join(isolate.TempDir(t), "acme", "stopped.json")
	if err := HoldStopped(path, []string{"gone"}, "stop", t0); err != nil {
		t.Fatal(err)
	}
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n+2)
	for i := range n {
		wg.Go(func() { errs <- HoldStopped(path, []string{fmt.Sprintf("builder-%d", i)}, "stop", t0) })
	}
	wg.Go(func() { errs <- HoldParked(path, "parked", "park", "", t0) })
	wg.Go(func() {
		_, err := ReleaseStopped(path, []string{"gone"})
		errs <- err
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	h, err := ReadStopped(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if _, ok := h[fmt.Sprintf("builder-%d", i)]; !ok {
			t.Errorf("builder-%d's hold was lost: %d holds, want %d", i, len(h), n+1)
		}
	}
	if _, ok := h["parked"]; !ok {
		t.Error("the park's hold was lost")
	}
	if _, ok := h["gone"]; ok {
		t.Error("the release was lost: gone is held")
	}
}
