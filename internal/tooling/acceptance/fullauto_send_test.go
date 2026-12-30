package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// fullAutoSend is the send part of the full-auto case: two notes sent to one builder at once,
// while the fleet's rounds hold its turn through a slow list, are each posted, and neither names
// a second command for a person to run.
func fullAutoSend(t *testing.T) {
	t.Parallel()
	dir, env, run := heldAndDeclared(t)
	roster := filepath.Join(dir, "skein.toml")
	body := readFile(roster) + "\n[send]\nwait = \"20s\"\n"
	if err := os.WriteFile(roster, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := rostertree.ParseRoster(roster, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	wait := f.SendWait()
	if err := os.WriteFile(filepath.Join(env["CLAUDE_CONFIG_DIR"], "fake-mode"), []byte("late"), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	got := make([]clitest.Result, 2)
	took := make([]time.Duration, 2)
	for i, text := range []string{"the first", "the second"} {
		wg.Go(func() {
			start := time.Now()
			got[i] = run("agent", "send", "builder-1", text, "--apply")
			took[i] = time.Since(start)
		})
	}
	wg.Wait()
	for i, r := range got {
		posted(t, r)
		if r.Code != 0 || !strings.Contains(r.Out(), notePosted) || strings.Contains(r.Out(), "release") {
			t.Errorf("send %d under a held turn: exit %d, want it posted with no second command:\n%s", i+1, r.Code, r.Out())
		}
		if took[i] > wait+time.Minute {
			t.Errorf("send %d took %s, past [send] wait %s and the Engine's bound on a command", i+1, took[i], wait)
		}
	}
}
