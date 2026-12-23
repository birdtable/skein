package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Two sends to one builder at once through the Engine's worker, one while
// the other holds the fleet's turn through a list that takes two seconds
// to read: it waits for the turn, within [send] wait, and delivers.
// Both end 0, and neither names a second command.
//
// What it costs when this fails: a note sent while a round or another send
// holds the turn is left queued, and someone runs skein agent send by --held hand,
// or nobody does and the agent never reads it.
func TestASendUnderAHeldTurnWaitsAndDelivers(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode"), []byte("late"), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([]clitest.Result, 2)
	for i, text := range []string{"the first", "the second"} {
		wg.Go(func() { got[i] = run("agent", "send", "builder-1", text, "--apply") }) // whichever reads first holds the turn
	}
	wg.Wait()
	for i, r := range got {
		posted(t, r)
		if r.Code != 0 || !strings.Contains(r.Out(), "handed to its hook") || strings.Contains(r.Out(), "release") {
			t.Errorf("send %d under a held turn: exit %d, want it delivered with no second command:\n%s", i+1, r.Code, r.Out())
		}
	}
}
