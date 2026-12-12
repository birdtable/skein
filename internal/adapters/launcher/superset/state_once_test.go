package superset

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Sessions asked about side by side, as a send's read asks them, cost one
// snapshot and no terminals list while each one's terminal is in it.
//
// What it costs when this fails: a send starts a superset process for each
// workspace at once, 139% of a core on a machine with none to spare.
func TestStatesAskedTogetherReadOneSnapshotNotAListEach(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	ctx := context.Background()
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t), Env: func(string) string { return "" }}
	var hs []spec.Handle
	for _, a := range []string{"builder-1", "builder-2", "builder-3", "builder-4"} {
		c := cmd
		c.Dir = "/w/" + a
		h, err := s.Start(ctx, "acme", a, c)
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, h)
	}
	before := strings.Count(calledSuperset(t, dir), "terminals list")
	var wg sync.WaitGroup
	for _, h := range hs {
		wg.Go(func() {
			if hold, _, err := s.State(ctx, h); err != nil || hold.Is != spec.HoldHeld {
				t.Errorf("%s: %v %v", h.Agent, hold.Is, err)
			}
		})
	}
	wg.Wait()
	c := calledSuperset(t, dir)
	if n := strings.Count(c, "terminals list") - before; n != 0 {
		t.Errorf("%d terminals list calls for sessions the snapshot holds:\n%s", n, c)
	}
}
