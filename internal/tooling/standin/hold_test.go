package standin

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder nothing removes, as a test killed before its cleanup leaves it,
// does not keep its hold running.
func TestAHoldOnAFolderNeverRemovedEndsAtItsBound(t *testing.T) { //nolint:paralleltest // serial: it sets holdBound
	was := holdBound
	holdBound = time.Second
	t.Cleanup(func() { holdBound = was })
	dir, done := t.TempDir(), make(chan struct{})
	go func() {
		defer close(done)
		hold(sys{}, []string{holdArg, dir})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the hold still runs 10 s on, with a bound of 1 s")
	}
}

// A placed stand-in runs as long as holdBound says, not go-testkit's own
// limit: with a short bound it is ended before a sleep that outlasts it.
//
// What it costs when this fails: every stand-in's session dies at 10 minutes,
// and a run that watches its agents longer, as the silent budget does, sees
// them all change state at once.
func TestAPlacedStandInRunsAsLongAsTheHoldBound(t *testing.T) { //nolint:paralleltest // serial: it sets holdBound
	was := holdBound
	holdBound = time.Second
	t.Cleanup(func() { holdBound = was })
	out, code := isolate.Exec(t, "", nil, "", Place(t, isolate.TempDir(t), "tmux"), holdArg, "30")
	if code != 125 || !strings.Contains(out, "fake: ended:") {
		t.Errorf("code %d, output %q: the run was not ended at its bound", code, out)
	}
}
