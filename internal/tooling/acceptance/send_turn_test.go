package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Two sends to one builder at once in a fleet the Engine keeps, whose rounds
// hold the turn through a list that takes two seconds to read: each is
// posted, exit 0, and neither names a second command.
//
// What it costs when this fails: a note sent while a round holds the turn is
// said to be refused, and its sender sends it again or releases it by hand.
func TestASendUnderAHeldTurnIsPosted(t *testing.T) {
	t.Parallel()
	_, env, run := heldAndDeclared(t)
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode"), []byte("late"), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([]clitest.Result, 2)
	for i, text := range []string{"the first", "the second"} {
		wg.Go(func() { got[i] = run("agent", "send", "builder-1", text, "--apply") })
	}
	wg.Wait()
	for i, r := range got {
		posted(t, r)
		if r.Code != 0 || !strings.Contains(r.Out(), notePosted) || strings.Contains(r.Out(), "release") {
			t.Errorf("send %d under a held turn: exit %d, want it posted with no second command:\n%s", i+1, r.Code, r.Out())
		}
	}
}
